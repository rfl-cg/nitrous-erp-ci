// edicao-58: documento já lançado (compra) ou concretizado (venda) que muda de fornecedor, cliente ou itens pede aprovação de novo. A
// gravação é recusada e desfeita, então a recusa leva a alteração proposta, guardada fora da transação; o pedido feito depois é o dela
// (a impressão do documento como ficaria) e salvar a mesma alteração é o que o usa. A conferência continua a única (sqlVale).
package aprovacao

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// CodigoNecessariaAlteracao é a recusa que tem saída pelo pedido de aprovação da alteração: a tela oferece o botão por este código.
const CodigoNecessariaAlteracao = CodigoNecessaria + "_alteracao"

// Conteudo é o documento lançado antes de uma gravação.
type Conteudo struct {
	retrato
	hash   []byte
	nome   string // fornecedor ou cliente
	partes map[string]string
}

// LerConteudo guarda como o documento está, antes de regravar.
func LerConteudo(ctx context.Context, tx pgx.Tx, tipo Tipo, id uuid.UUID) (*Conteudo, error) {
	a, err := carregarAlvo(ctx, tx, tipo, id)
	if err != nil {
		return nil, err
	}
	c := &Conteudo{nome: a.descricao}
	if c.retrato, err = lerRetrato(ctx, tx, tipo, id); err != nil {
		return nil, err
	}
	return c, tx.QueryRow(ctx, `SELECT app_hash_documento($1, $2), app_partes_documento($1, $2)`, string(tipo), id).Scan(&c.hash, &c.partes)
}

// Trocou diz se o fornecedor, o cliente ou os itens são outros agora, pelo que a pessoa escolhe (nome e unidade do cadastro não contam).
// Sem conteúdo anterior (documento ainda não lançado), não.
func (c *Conteudo) Trocou(ctx context.Context, tx pgx.Tx, tipo Tipo, id uuid.UUID) (bool, error) {
	if c == nil {
		return false, nil
	}
	agora, err := lerRetrato(ctx, tx, tipo, id)
	if err != nil {
		return false, err
	}
	return c.pessoa != agora.pessoa || len(diferencas(tipo, c.linhas, agora.linhas)) > 0, nil
}

// CodigoPropostaMudou: o pedido era para uma alteração que já não é a guardada (outra foi tentada depois). Nada é aprovado.
const CodigoPropostaMudou = "aprovacao_alteracao_mudou"

// PropostaDoErro é a impressão do documento como ficaria na alteração que a recusa levou; nil quando o erro não é dela. Quem guarda a
// recusa para liberar depois devolve a impressão no pedido (SolicitarAprovacaoInput.Proposta).
func PropostaDoErro(erro error) []byte {
	var e erroDaAlteracao
	if !errors.As(erro, &e) {
		return nil
	}
	return e.p.hash
}

type conteudoNovoChave struct{}

// ComConteudoNovo marca a gravação que trocou o fornecedor ou os itens de uma compra lançada: o pagamento no ato dela só se cobre com uma
// aprovação ainda não usada (voltar ao de antes é outra troca).
func ComConteudoNovo(ctx context.Context) context.Context {
	return context.WithValue(ctx, conteudoNovoChave{}, true)
}

func conteudoNovo(ctx context.Context) bool {
	v, _ := ctx.Value(conteudoNovoChave{}).(bool)
	return v
}

type proposta struct {
	tipo      Tipo
	alvo      uuid.UUID
	doc       alvo
	descricao string
	base      []byte
	hash      []byte
	partes    map[string]string
	mudancas  *AprovacaoMudancas
	// de quem são os nomes no texto (lgpd-59): quem fica no documento e, na troca, quem sai
	pessoa, pessoaAntes *uuid.UUID
}

type erroDaAlteracao struct {
	error
	p proposta
}

func (e erroDaAlteracao) Unwrap() error { return e.error }

// RecusarAlteracao troca a recusa de alçada da edição de um documento já lançado (antes não nulo) pela que diz o que mudou e a saída,
// levando a alteração proposta. Qualquer outro erro, ou gravação que não mude o conteúdo, volta como veio.
func RecusarAlteracao(ctx context.Context, tx pgx.Tx, erro error, tipo Tipo, id uuid.UUID, antes *Conteudo) error {
	var ae *apperr.Error
	if antes == nil || !errors.As(erro, &ae) || ae.Code != CodigoNecessaria {
		return erro
	}
	p := proposta{tipo: tipo, alvo: id}
	var err error
	if p.doc, err = carregarAlvo(ctx, tx, tipo, id); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT app_hash_documento($1, $2), app_partes_documento($1, $2)`, string(tipo), id).Scan(&p.hash, &p.partes); err != nil {
		return err
	}
	if string(p.hash) == string(antes.hash) {
		return erro
	}
	// a base é calculada com o tipo do pedido: é com ele que o banco a confere depois
	p.base = antes.hash
	agora, err := lerRetrato(ctx, tx, tipo, id)
	if err != nil {
		return err
	}
	p.mudancas = mudancasEntre(tipo, antes.retrato, agora, antes.nome, p.doc.descricao)
	p.pessoa = num.UUIDOuNil(agora.pessoa)
	if p.mudancas.Pessoa != nil {
		p.pessoaAntes = num.UUIDOuNil(antes.pessoa)
	}
	// no resumo, fornecedor, cliente e itens valem pelo que a pessoa escolheu
	velhas := maps.Clone(antes.partes)
	if p.mudancas.Pessoa == nil {
		velhas["fornecedor"], velhas["cliente"] = p.partes["fornecedor"], p.partes["cliente"]
	}
	if len(p.mudancas.Linhas) == 0 {
		velhas["itens"] = p.partes["itens"]
	}
	oque := oQueMudou(velhas, p.partes)
	p.descricao = p.doc.descricao + " · Alteração: " + oque
	if frases := p.mudancas.frases(); frases != "" {
		p.descricao += ". " + frases
	}
	doc := "A compra já foi lançada"
	motivo := "é de " + br.Reais(p.doc.base) + ", acima da alçada"
	switch tipo {
	case Venda:
		doc = "A venda já foi concretizada"
		motivo = "é de " + br.Reais(p.doc.base) + " com desconto médio de " + num.S2(p.doc.desconto) + "%, acima da alçada"
	case Pagamento:
		motivo = "o pagamento automático excede a alçada de pagamento"
	}
	msg := fmt.Sprintf("%s e mudou (%s): %s. Solicite a aprovação desta alteração e, depois de aprovada, salve a mesma alteração.", doc, oque, motivo)
	return erroDaAlteracao{ComDocumento(apperr.ConflictCode(CodigoNecessariaAlteracao, msg), id, tipo), p}
}

// GuardarAlteracao grava, depois de a transação recusada ser desfeita, a alteração que a recusa levou (uma por pessoa e documento) e
// devolve o erro como veio.
func GuardarAlteracao(ctx context.Context, d *db.DB, erro error) error {
	var e erroDaAlteracao
	quem := dono(authctx.Atual(ctx))
	if !errors.As(erro, &e) || quem == uuid.Nil {
		return erro
	}
	p := e.p
	if err := d.Tx(ctx, func(tx pgx.Tx) error {
		// a recusa vale 72 horas para pedir; as vencidas saem pela retenção («aprovacao-propostas»)
		_, err := tx.Exec(ctx, `INSERT INTO aprovacao_propostas (tipo, alvo_id, usuario_id, loja_id, numero, descricao, valor, desconto, hash_base, hash, partes, mudancas, pessoa_id, pessoa_antes_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			ON CONFLICT (tenant_id, tipo, alvo_id, usuario_id) DO UPDATE SET loja_id = excluded.loja_id, numero = excluded.numero, descricao = excluded.descricao,
				valor = excluded.valor, desconto = excluded.desconto, hash_base = excluded.hash_base, hash = excluded.hash, partes = excluded.partes, mudancas = excluded.mudancas, pessoa_id = excluded.pessoa_id, pessoa_antes_id = excluded.pessoa_antes_id, criada_em = now()`,
			string(p.tipo), p.alvo, quem, p.doc.loja, p.doc.numero, p.descricao, p.doc.valor.String(), p.doc.desconto.String(), p.base, p.hash, p.partes, p.mudancas, p.pessoa, p.pessoaAntes)
		return err
	}); err != nil {
		return err
	}
	return erro
}

// pedirAlteracao abre (ou devolve) o pedido da última alteração recusada a quem pede, se o documento ainda é o de antes dela. Falso: não
// há alteração esperando, e vale o pedido comum. Quem pede «compra» recebe o pedido de pagamento quando foi a baixa automática que parou.
func (s *Service) pedirAlteracao(ctx context.Context, tx pgx.Tx, in SolicitarAprovacaoInput, out *Aprovacao) (bool, error) {
	tipos := []string{in.Tipo}
	if Tipo(in.Tipo) == Compra {
		tipos = append(tipos, string(Pagamento))
	}
	p := proposta{alvo: in.AlvoID}
	err := tx.QueryRow(ctx, `SELECT tipo, loja_id, numero, descricao, valor, desconto, hash_base, hash, partes, mudancas, pessoa_id, pessoa_antes_id FROM aprovacao_propostas
		WHERE alvo_id = $1 AND tipo = ANY($2) AND usuario_id = $3 AND criada_em > now() - interval '72 hours' AND app_hash_confere(hash_base, tipo, alvo_id)
		ORDER BY criada_em DESC LIMIT 1`, in.AlvoID, tipos, dono(authctx.Atual(ctx))).
		Scan(&p.tipo, &p.doc.loja, &p.doc.numero, &p.descricao, &p.doc.valor, &p.doc.desconto, &p.base, &p.hash, &p.partes, &p.mudancas, &p.pessoa, &p.pessoaAntes)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if len(in.Proposta) > 0 && !bytes.Equal(in.Proposta, p.hash) {
		return false, apperr.ConflictCode(CodigoPropostaMudou, "A alteração salva deste documento não corresponde mais a este pedido: outra foi tentada depois. Nada foi aprovado. Solicite ao agente que envie novamente.")
	}
	if err := perms.RequireLoja(ctx, tx, p.doc.loja); err != nil {
		return false, err
	}
	if err := s.atualizar(ctx, tx, &in.AlvoID, nil); err != nil {
		return false, err
	}
	var aprovada bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM aprovacoes WHERE tipo = $1 AND alvo_id = $2 AND estado = 'aprovada' AND consumida_em IS NULL AND hash_alvo = $3 AND (fluxo IS NULL OR expira_em > now()))`,
		string(p.tipo), in.AlvoID, p.hash).Scan(&aprovada); err != nil {
		return false, err
	}
	if aprovada {
		return false, apperr.Conflict("Esta alteração já está aprovada: salve a alteração.")
	}
	var pend uuid.UUID
	var mesma bool
	err = tx.QueryRow(ctx, `SELECT id, coalesce(hash_alvo = $3, false) FROM aprovacoes WHERE tipo = $1 AND alvo_id = $2 AND estado = 'pendente' FOR UPDATE`,
		string(p.tipo), in.AlvoID, p.hash).Scan(&pend, &mesma)
	switch {
	case err == nil && mesma:
		um := make([]Aprovacao, 1)
		if um[0], err = obter(ctx, tx, pend, false); err != nil {
			return false, err
		}
		if err := marcarPodeDecidir(ctx, tx, um); err != nil {
			return false, err
		}
		*out = um[0]
		return true, nil
	case err == nil:
		if _, err := tx.Exec(ctx, `UPDATE aprovacoes SET estado = 'cancelada', decidida_em = now() WHERE id = $1`, pend); err != nil {
			return false, err
		}
		if err := audit.Log(ctx, tx, "aprovacao", pend, "cancelada", map[string]string{"motivo": "pedido de outra alteração"}); err != nil {
			return false, err
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return false, err
	}
	p.doc.descricao = p.descricao
	return true, s.abrirPedido(ctx, tx, p.tipo, in.AlvoID, p.doc, in.Motivo, nil, &p, tetoPedido{}, out)
}
