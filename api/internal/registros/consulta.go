package registros

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// motivoTecnicos é a resposta da fonte que ainda não existe (REG-02 não autorizado). A saída do contêiner nunca é lida.
const motivoTecnicos = "Registros técnicos ainda não são armazenados no servidor."

const (
	motivoDemora = "A consulta demorou mais que o limite. Reduza o período ou use os filtros."
	motivoFalha  = "Não foi possível consultar esta fonte agora."
)

// linha é o que as funções do banco devolvem.
type linha struct {
	fonte, atorTipo, canal, objetoTipo, area, acao, gravidade, resultado, codigoErro, operacao, origem string
	id                                                                                                 uuid.UUID
	quando                                                                                             time.Time
	empresa, loja, objeto, atorID                                                                      *uuid.UUID
	atorSufixo                                                                                         string
}

// porta é por onde a consulta entra: a empresa (RLS, como nitrous_app) ou o dono (funções SECURITY DEFINER, como nitrous_sys).
type porta struct{ console bool }

// emFonte roda fn numa transação própria, com o teto de tempo: uma fonte que falha não derruba as outras.
func (s *Service) emFonte(ctx context.Context, a porta, fn func(pgx.Tx) error) error {
	run := s.db.Tx
	if a.console {
		run = s.db.SysTx
	}
	if err := ctx.Err(); err != nil {
		return err // o prazo do pedido acabou: a fonte nem é consultada
	}
	return run(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('statement_timeout', $1, true)`, strconv.FormatInt(s.Prazo.Milliseconds(), 10)); err != nil {
			return err
		}
		return fn(tx)
	})
}

// comPrazo é o teto do pedido inteiro, além do teto de cada consulta: a fonte que não responder a tempo aparece marcada.
func (s *Service) comPrazo(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, s.PrazoTotal)
}

// falhaDaFonte registra a falha e devolve a fonte marcada; se quem desistiu foi quem pediu, devolve o erro.
func falhaDaFonte(ctx context.Context, fonte string, err error) (FonteRegistros, error) {
	if ctx.Err() != nil {
		return FonteRegistros{}, ctx.Err()
	}
	motivo := motivoFalha
	// o pacote db já troca o estouro do statement_timeout por «indisponível» (503)
	if e, ok := apperr.As(err); (ok && e.Kind == apperr.KindUnavailable) || errors.Is(err, context.DeadlineExceeded) {
		motivo = motivoDemora
	}
	slog.ErrorContext(ctx, "fonte de registros indisponível", "area", fonte, "err", err)
	return FonteRegistros{Fonte: fonte, Motivo: motivo}, nil
}

func ler(ctx context.Context, tx pgx.Tx, a porta, fonte string, filtro map[string]any, limite int) ([]linha, error) {
	b, err := json.Marshal(filtro)
	if err != nil {
		return nil, err
	}
	fn, ator := "app_registros_listar", "ator_id"
	if a.console {
		fn, ator = "app_console_registros_listar", "ator_rotulo"
	}
	rows, err := tx.Query(ctx, `SELECT fonte, id, quando, empresa, loja, ator_tipo, `+ator+`, canal, objeto_tipo, objeto, area, acao, gravidade, resultado, codigo_erro, operacao, operacao_origem
		FROM `+fn+`($1, $2::jsonb, $3)`, fonte, string(b), limite)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (linha, error) {
		var l linha
		var quem any = &l.atorID
		if a.console {
			quem = &l.atorSufixo
		}
		err := r.Scan(&l.fonte, &l.id, &l.quando, &l.empresa, &l.loja, &l.atorTipo, quem, &l.canal, &l.objetoTipo, &l.objeto, &l.area, &l.acao,
			&l.gravidade, &l.resultado, &l.codigoErro, &l.operacao, &l.origem)
		return l, err
	})
}

// lerUm é o registro de um id numa fonte da empresa, com os mesmos filtros de loja da lista.
func lerUm(ctx context.Context, tx pgx.Tx, fonte string, id uuid.UUID, filtro map[string]any) ([]linha, error) {
	b, err := json.Marshal(filtro)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT fonte, id, quando, empresa, loja, ator_tipo, ator_id, canal, objeto_tipo, objeto, area, acao, gravidade, resultado, codigo_erro, operacao, operacao_origem
		FROM app_registros_um($1, $2, $3::jsonb)`, fonte, id, string(b))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (l linha, err error) {
		err = r.Scan(&l.fonte, &l.id, &l.quando, &l.empresa, &l.loja, &l.atorTipo, &l.atorID, &l.canal, &l.objetoTipo, &l.objeto, &l.area, &l.acao,
			&l.gravidade, &l.resultado, &l.codigoErro, &l.operacao, &l.origem)
		return l, err
	})
}

// maisRecente ordena por (quando, fonte, id) decrescente: a mesma ordem em toda fonte, na junção e no cursor.
func maisRecente(a, b linha) int {
	if c := b.quando.Compare(a.quando); c != 0 {
		return c
	}
	if a.fonte != b.fonte {
		if a.fonte > b.fonte {
			return -1
		}
		return 1
	}
	return bytes.Compare(b.id[:], a.id[:])
}

// juntar consulta as fontes com o limite de cada uma e devolve tudo em ordem.
func (s *Service) juntar(ctx, prazo context.Context, a porta, c consulta, limite int) ([]linha, []FonteRegistros, error) {
	var todas []linha
	fontes := []FonteRegistros{}
	for _, f := range c.fontes {
		var ls []linha
		err := s.emFonte(prazo, a, func(tx pgx.Tx) (e error) { ls, e = ler(ctx, tx, a, f, c.daFonte(f), limite); return e })
		if err != nil {
			marca, fatal := falhaDaFonte(ctx, f, err)
			if fatal != nil {
				return nil, nil, fatal
			}
			fontes = append(fontes, marca)
			continue
		}
		fontes = append(fontes, FonteRegistros{Fonte: f, Disponivel: true})
		todas = append(todas, ls...)
	}
	if c.tecnicos {
		fontes = append(fontes, FonteRegistros{Fonte: "tecnicos", Motivo: motivoTecnicos})
	}
	slices.SortFunc(todas, maisRecente)
	return todas, fontes, nil
}

type contagem struct {
	balde           *time.Time
	gravidade, area *string
	total           int
}

func contar(ctx context.Context, tx pgx.Tx, a porta, fonte string, filtro map[string]any, balde string, limite int) ([]contagem, error) {
	b, err := json.Marshal(filtro)
	if err != nil {
		return nil, err
	}
	fn := "app_registros_contar"
	if a.console {
		fn = "app_console_registros_contar"
	}
	rows, err := tx.Query(ctx, `SELECT balde, gravidade, area, total FROM `+fn+`($1, $2::jsonb, $3, $4)`, fonte, string(b), balde, limite)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (contagem, error) {
		var c contagem
		return c, r.Scan(&c.balde, &c.gravidade, &c.area, &c.total)
	})
}

// pagina monta a página pedida (sem nomes: quem chama os preenche, conforme o que pode ver).
func (s *Service) pagina(ctx context.Context, a porta, c consulta) (PaginaRegistros, []linha, error) {
	out := PaginaRegistros{Items: []RegistroCentral{}, Page: c.jan.Page, PerPage: c.jan.Per, De: c.de, Ate: c.ate, TotalExato: true}
	// um prazo só para as linhas e as contagens
	prazo, cancel := s.comPrazo(ctx)
	defer cancel()
	// uma linha a mais por fonte diz se há continuação
	linhas, fontes, err := s.juntar(ctx, prazo, a, c, c.jan.Page*c.jan.Per+1)
	if err != nil {
		return out, nil, err
	}
	out.Fontes = fontes
	inicio := min(c.jan.Offset(), len(linhas))
	fim := min(inicio+c.jan.Per, len(linhas))
	pagina := linhas[inicio:fim]
	if fim < len(linhas) {
		u := pagina[len(pagina)-1]
		out.Proximo = cursor{em: u.quando.UTC(), fonte: u.fonte, id: u.id}.texto()
	}
	for i := range fontes {
		if !fontes[i].Disponivel {
			if fontes[i].Fonte != "tecnicos" {
				// falta uma fonte: o total não é exato, e um cursor saltaria as linhas dela quando voltasse
				out.TotalExato, out.Proximo = false, ""
			}
			continue
		}
		var n []contagem
		err := s.emFonte(prazo, a, func(tx pgx.Tx) (e error) {
			n, e = contar(ctx, tx, a, fontes[i].Fonte, c.base, "", totalMax)
			return e
		})
		if err != nil {
			if _, fatal := falhaDaFonte(ctx, fontes[i].Fonte, err); fatal != nil {
				return out, nil, fatal
			}
			out.TotalExato = false
			continue
		}
		for _, x := range n {
			out.Total += x.total
		}
	}
	if out.Total >= totalMax {
		out.Total, out.TotalExato = totalMax, false
	}
	return out, pagina, nil
}

var tipoDaFonte = map[string]string{"alteracoes": "alteracoes", "acessos": "acessos", "integracoes": "integracoes", "banco": "integracoes",
	"notas": "integracoes", "console": "console", "eventos": "tarefas", "entregas": "tarefas"}

// registro converte a linha no formato único, sem os nomes.
func registro(l linha) RegistroCentral {
	return RegistroCentral{ID: l.id, Fonte: l.fonte, Quando: l.quando, Gravidade: l.gravidade, Tipo: tipoDaFonte[l.fonte], Area: l.area,
		AreaNome: nomesArea[l.area], Acao: l.acao, Rotulo: rotulo(l), Resultado: l.resultado, CodigoErro: l.codigoErro, Empresa: l.empresa,
		Loja: l.loja, Canal: l.canal, ObjetoTipo: l.objetoTipo, Objeto: l.objeto, Operacao: l.operacao}
}
