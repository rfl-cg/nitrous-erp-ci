// Package idempotencia guarda a resposta da criação na mesma transação do documento.
package idempotencia

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/retencao"
	"nitrous/api/internal/platform/token"
)

const (
	// MaxChave é o tamanho máximo da chave.
	MaxChave = 64
	// Cabecalho é o nome do cabeçalho HTTP.
	Cabecalho = "Idempotency-Key"
	// CodigoSalvaEmOutraLoja vira o `type` do problema: a tela pergunta se é para salvar outro e a fila do campo não insiste.
	CodigoSalvaEmOutraLoja = "salva-em-outra-loja"
)

var chaveValida = regexp.MustCompile(`^[\x21-\x7e]{1,64}$`)

type pedido struct {
	rota, chave, hash string
	repetida          func()
	// invalido guarda o erro de chave ou de corpo: quem responde é Criar, depois que o service
	// conferiu a permissão (quem não pode criar recebe 403, não 422).
	invalido error
	// daTela: a gravação veio de uma tela, que diz a loja em que está (httpapi.CabecalhoLoja). Só nela a chave vale entre lojas.
	daTela bool
}

type pedidoKey struct{}

// ComChave prepara o contexto do MCP. A reserva ocorre no service, depois da autorização.
func ComChave(ctx context.Context, rota, chave string, entrada any) (context.Context, error) {
	if chave == "" {
		return ctx, nil
	}
	if err := ValidarChave(chave); err != nil {
		return context.WithValue(ctx, pedidoKey{}, pedido{rota: rota, chave: chave, invalido: err}), nil
	}
	corpo, err := json.Marshal(entrada)
	if err != nil {
		return ctx, err
	}
	hash, err := HashJSON(corpo)
	if err != nil {
		return context.WithValue(ctx, pedidoKey{}, pedido{rota: rota, chave: chave, invalido: err}), nil
	}
	return context.WithValue(ctx, pedidoKey{}, pedido{rota: rota, chave: chave, hash: hash}), nil
}

// ValidarChave confere o formato (ASCII visível, 1 a 64 caracteres).
func ValidarChave(chave string) error {
	if !chaveValida.MatchString(chave) {
		return apperr.InvalidMsg("Idempotency-Key deve ter de 1 a 64 caracteres ASCII visíveis, sem espaços.")
	}
	return nil
}

// HashJSON é o SHA-256 do JSON canônico (chaves em ordem, sem espaços): o mesmo conteúdo com outra formatação
// não é "corpo diferente". JSON com membros repetidos, inclusive com caixa diferente, é recusado. Corpo que não é JSON entra como veio.
// O código de gerente fica de fora: ele autoriza o pedido e não o muda, então quem perdeu a resposta de uma gravação liberada e a
// reenvia (com ou sem o código) recebe a resposta original em vez de pagar de novo.
func HashJSON(corpo []byte) (string, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(corpo))
	dec.UseNumber()
	if err := dec.Decode(&v); err == nil && dec.Decode(new(any)) == io.EOF {
		tokens := json.NewDecoder(bytes.NewReader(corpo))
		tokens.UseNumber()
		if err := validarMembrosJSON(tokens); err != nil {
			return "", err
		}
		if m, ok := v.(map[string]any); ok {
			delete(m, "codigo_gerente")
		}
		if c, err := json.Marshal(v); err == nil {
			corpo = c
		}
	}
	return token.HashHexDe(corpo), nil
}

// validarMembrosJSON percorre um valor já validado pelo decoder, com um conjunto de nomes por objeto.
func validarMembrosJSON(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	var nomes map[string]struct{}
	if delim == '{' {
		nomes = make(map[string]struct{})
	}
	for dec.More() {
		if delim == '{' {
			tok, err := dec.Token()
			if err != nil {
				return err
			}
			nome := strings.Map(dobraNomeJSON, tok.(string))
			if _, existe := nomes[nome]; existe {
				return apperr.InvalidMsg("O corpo JSON contém membros repetidos no mesmo objeto.")
			}
			nomes[nome] = struct{}{}
		}
		if err := validarMembrosJSON(dec); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}

// dobraNomeJSON escolhe o menor rune do ciclo, aplicando a mesma equivalência
// de strings.EqualFold que encoding/json usa para encontrar campos de structs.
func dobraNomeJSON(r rune) rune {
	for {
		proximo := unicode.SimpleFold(r)
		if proximo <= r {
			return proximo
		}
		r = proximo
	}
}

// Criar roda gravar na transação do negócio. O service confere a permissão da operação
// antes de chamar Criar. Na repetição, gravar não roda e o acesso à loja é conferido.
func Criar[T any](ctx context.Context, d *db.DB, gravar func(pgx.Tx) (T, error)) (out T, repetida bool, err error) {
	req, temChave := ctx.Value(pedidoKey{}).(pedido)
	if temChave && req.invalido != nil {
		return out, false, req.invalido
	}
	p := authctx.Atual(ctx)
	err = d.Tx(ctx, func(tx pgx.Tx) error {
		if !temChave {
			out, err = gravar(tx)
			return err
		}
		if err := perms.RequireLoja(ctx, tx, p.LojaID); err != nil {
			return err
		}
		ator := p.AtorID()
		escopos := []string{strings.Join([]string{p.TenantID.String(), ator.String(), p.LojaID.String(), req.rota, req.chave}, "/")}
		if req.daTela {
			// sem a loja: a mesma tela em duas lojas ao mesmo tempo grava uma vez só
			escopos = append(escopos, strings.Join([]string{p.TenantID.String(), ator.String(), req.rota, req.chave}, "/"))
		}
		for _, escopo := range escopos {
			var livre bool
			if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1, 0))", escopo).Scan(&livre); err != nil {
				return err
			}
			if !livre {
				return apperr.Conflict("Já existe uma chamada em processamento com esta Idempotency-Key. Aguarde e tente novamente.")
			}
		}

		// Vale a chave da loja da sessão. Vinda de uma tela, vale também a de outra loja com o mesmo conteúdo, que é o reenvio da
		// mesma operação («Gravar na loja B» depois de a resposta se perder, TROCA-LOJA-63B). Na API e no MCP a chave segue por loja.
		// `loja_id = ANY(lojas)` mantém a consulta no índice único.
		var hash string
		var corpo []byte
		var loja uuid.UUID
		err := tx.QueryRow(ctx, `SELECT hash_corpo, resposta, loja_id FROM chaves_idempotencia
			WHERE usuario_id = $1 AND loja_id = ANY(ARRAY(SELECT id FROM lojas)) AND rota = $3 AND chave = $4 AND expira_em >= now()
			  AND (loja_id = $2 OR ($5 AND hash_corpo = $6))
			ORDER BY loja_id = $2 DESC, criada_em LIMIT 1`,
			ator, p.LojaID, req.rota, req.chave, req.daTela, req.hash).Scan(&hash, &corpo, &loja)
		if err == nil {
			if loja != p.LojaID {
				return salvaEmOutraLoja(ctx, tx, loja)
			}
			if hash != req.hash {
				return apperr.InvalidMsg("Esta Idempotency-Key já foi usada com outro conteúdo. Use uma nova chave para uma nova requisição.")
			}
			repetida = true
			return json.Unmarshal(corpo, &out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		out, err = gravar(tx)
		if err != nil {
			return err
		}
		corpo, err = json.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO chaves_idempotencia (id, tenant_id, usuario_id, loja_id, chave, rota, hash_corpo, resposta)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7)
			ON CONFLICT (tenant_id, usuario_id, loja_id, rota, chave) DO UPDATE
			SET hash_corpo = EXCLUDED.hash_corpo, resposta = EXCLUDED.resposta,
			    criada_em = EXCLUDED.criada_em, expira_em = EXCLUDED.expira_em`,
			uuid.Must(uuid.NewV7()), ator, p.LojaID, req.chave, req.rota, req.hash, corpo)
		return err
	})
	if err == nil && repetida && req.repetida != nil {
		req.repetida()
	}
	return out, repetida, err
}

// salvaEmOutraLoja recusa o reenvio de uma operação já gravada em outra loja. O nome só aparece para quem tem acesso a ela.
func salvaEmOutraLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error {
	ids, todas, err := perms.Lojas(ctx, tx)
	if err != nil {
		return err
	}
	// a loja é a que estava selecionada ao salvar: um cadastro da empresa não «pertence» a ela, e o texto não diz que pertence
	onde := "com outra loja selecionada"
	if todas || slices.Contains(ids, loja) {
		var nome string
		if err := tx.QueryRow(ctx, `SELECT nome FROM lojas WHERE id = $1`, loja).Scan(&nome); err != nil {
			return err
		}
		onde = "com a loja «" + nome + "» selecionada"
	}
	return apperr.ConflictCode(CodigoSalvaEmOutraLoja, "Esta operação já foi salva "+onde+". Nada foi salvo novamente. Confira se o registro já existe antes de salvar outro.")
}

// Tx é o Criar para o service que já grava dentro de `func(tx) error` e deixa o resultado em *out: sem chave, é só a
// transação de sempre; com chave, a resposta guardada volta em *out na repetição, sem gravar de novo.
func Tx[T any](ctx context.Context, d *db.DB, out *T, gravar func(pgx.Tx) error) error {
	v, _, err := Criar(ctx, d, func(tx pgx.Tx) (T, error) {
		err := gravar(tx)
		return *out, err
	})
	if err == nil {
		*out = v
	}
	return err
}

// ComIdempotencia indica se a resposta precisa ser estável para repetições.
func ComIdempotencia(ctx context.Context) bool {
	_, ok := ctx.Value(pedidoKey{}).(pedido)
	return ok
}

// MesmaChave confere se a requisição usa a chave de um rascunho já identificado pelo cliente.
func MesmaChave(ctx context.Context, chave string) bool {
	p, ok := ctx.Value(pedidoKey{}).(pedido)
	return ok && p.chave == chave
}

// Expurgar apaga, em lotes e entre empresas, as chaves vencidas.
func Expurgar(ctx context.Context, d *db.DB) (int64, error) {
	var total int64
	for ctx.Err() == nil {
		var n int64
		err := d.SysTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `DELETE FROM chaves_idempotencia WHERE id IN (SELECT id FROM chaves_idempotencia WHERE expira_em < now() LIMIT 1000)`)
			n = tag.RowsAffected()
			return err
		})
		total += n
		if err != nil || n < 1000 {
			return total, err
		}
	}
	return total, ctx.Err()
}

// RotinaRetencao é a rotina das chaves vencidas no registro único (platform/retencao): a primeira rodada, 2 minutos depois
// da subida, e as seguintes a cada hora.
func RotinaRetencao(d *db.DB) retencao.Rotina {
	return retencao.Rotina{
		Nome: "idempotencia", Tabelas: []string{"chaves_idempotencia"}, Intervalo: time.Hour, Atraso: 2 * time.Minute,
		Regra:    "chaves de idempotência vencidas (expira_em < agora)",
		Executar: func(ctx context.Context) (int64, error) { return Expurgar(ctx, d) },
	}
}
