package aprovacao

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/token"
)

// Q14: quem aprova o pedido de um agente libera, no mesmo clique, o limite que barrou a execução. Aqui ficam as peças que o
// aprovacaomcp e as vendas partilham (as vendas já importam este pacote).

type chaveGerenteAprovador struct{}

type gerenteAprovador struct {
	funcionario  uuid.UUID
	nome, codigo string
}

// ComGerenteAprovador faz a gravação seguinte contar como se o gerente tivesse digitado o próprio código. Só o aprovacaomcp chama,
// depois de conferir que quem aprova tem código de gerente e não é quem pediu. O código é sorteado e nunca sai do servidor.
func ComGerenteAprovador(ctx context.Context, funcionario uuid.UUID, nome string) context.Context {
	return context.WithValue(ctx, chaveGerenteAprovador{}, gerenteAprovador{funcionario, nome, "aprovador:" + token.URL(16)})
}

// GerenteAprovador devolve o gerente que está liberando pela aprovação e o código interno que o representa.
func GerenteAprovador(ctx context.Context) (funcionario uuid.UUID, nome, codigo string, ok bool) {
	g, ok := ctx.Value(chaveGerenteAprovador{}).(gerenteAprovador)
	return g.funcionario, g.nome, g.codigo, ok
}

// DocumentoDoErro devolve o documento que um erro de limite ou de alçada diz esperar aprovação (ComDocumento). Havendo mais de um
// tipo (o pagamento automático de uma compra), o que falta é o último.
func DocumentoDoErro(erro error) (Tipo, uuid.UUID, bool) {
	var e erroDoDocumento
	if !errors.As(erro, &e) || len(e.tipos) == 0 {
		return "", uuid.Nil, false
	}
	return e.tipos[len(e.tipos)-1], e.alvo, true
}

// NaHora devolve o service do pedido que nasce para ser decidido na mesma hora por «autor»: não manda link nem anuncia o pedido como
// pendente, e a trilha fica no nome de quem clicou (o pedido segue em nome de quem pediu, com os limites dele).
func (s Service) NaHora(autor authctx.Principal) *Service {
	s.autor = &autor
	return &s
}

// DoClique devolve o service da decisão dada no clique que executa na mesma hora (Q14): a aprovação nasce valendo só alguns minutos
// e presa ao documento. Se o servidor cair antes do desfecho, ela morre sozinha.
func (s Service) DoClique() *Service {
	s.doClique = true
	return &s
}

// validadeDoClique é o tempo para a execução, que roda logo em seguida, usar a aprovação.
const validadeDoClique = 2 // minutos

// Pendente é o pedido que já esperava decisão antes do clique: se a execução falhar, ele volta a esperar.
type Pendente struct {
	ID          uuid.UUID
	expiraEm    *time.Time
	fluxo, hash []byte
}

// PendenteDe devolve o pedido pendente do documento; o zero (ID Nil) quando não há.
func PendenteDe(ctx context.Context, tx pgx.Tx, tipo Tipo, alvo uuid.UUID) (Pendente, error) {
	var p Pendente
	err := tx.QueryRow(ctx, `SELECT id, expira_em, fluxo, hash_alvo FROM aprovacoes WHERE tipo = $1 AND alvo_id = $2 AND estado = 'pendente'`, string(tipo), alvo).
		Scan(&p.ID, &p.expiraEm, &p.fluxo, &p.hash)
	if err == pgx.ErrNoRows {
		return Pendente{}, nil
	}
	return p, err
}

// colunasDoPedidoRefeito passam iguais de um pedido para o que o substitui (devolução e escalada). Uma lista só: coluna nova em uma não fica
// de fora da outra.
const colunasDoPedidoRefeito = `tenant_id, loja_id, tipo, alvo_id, alvo_numero, alvo_descricao, valor, desconto, motivo_pedido,
	solicitante_id, solicitante_usuario_id, solicitante_nome, beneficiario_id, partes, hash_base, mudancas, offline_id,
	teto_chave, teto_periodo, teto_fim, pessoa_id, pessoa_antes_id, versao_preservada`

// Desfazer cancela o pedido ou a aprovação dada num clique que não terminou. A aprovação já usada fica como está. O pedido que já
// esperava antes do clique (antes) volta a esperar: os votos não se apagam, então ele renasce igual, sem o voto de quem clicou.
func (s *Service) Desfazer(ctx context.Context, id uuid.UUID, motivo string, antes Pendente) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE aprovacoes SET estado = 'cancelada', decidida_em = coalesce(decidida_em, now())
			WHERE id = $1 AND estado IN ('pendente', 'aprovada') AND consumida_em IS NULL`, id)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		a, err := obter(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if err := s.registrar(ctx, tx, a, eventos.AprovacaoCancelada, "cancelada", map[string]any{"motivo": motivo}); err != nil {
			return err
		}
		if antes.ID != id {
			return nil
		}
		novo := uuid.Must(uuid.NewV7())
		// outro pedido pendente do documento (quem pediu já pediu de novo): o índice só deixa um
		// x:ok sql: a lista de colunas é uma constante; os valores vão em $1 a $5
		tag, err = tx.Exec(ctx, `INSERT INTO aprovacoes (id, `+colunasDoPedidoRefeito+`, solicitada_em, fluxo, nivel, expira_em, escalar_em, escalada_de, hash_alvo)
			SELECT $2, `+colunasDoPedidoRefeito+`, solicitada_em, $3::jsonb, nivel, $4, escalar_em, id, $5
			FROM aprovacoes o WHERE o.id = $1 AND NOT EXISTS (SELECT 1 FROM aprovacoes x WHERE x.tipo = o.tipo AND x.alvo_id = o.alvo_id AND x.estado = 'pendente')`,
			id, novo, antes.fluxo, antes.expiraEm, antes.hash)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO aprovacao_votos (tenant_id, aprovacao_id, nivel, usuario_id, aprovado, canal, ip, aparelho, criado_em)
			SELECT tenant_id, $2, nivel, usuario_id, aprovado, canal, ip, aparelho, criado_em FROM aprovacao_votos WHERE aprovacao_id = $1 AND usuario_id <> $3`,
			id, novo, authctx.Atual(ctx).UserID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "aprovacao", novo, "devolvida", map[string]any{"de": id, "motivo": motivo})
	})
}

// Avisar anuncia o pedido que nasceu NaHora e ficou esperando mais uma pessoa; comLinks = false quando a troca de nível já os mandou.
func (s *Service) Avisar(ctx context.Context, id uuid.UUID, comLinks bool) error {
	return s.txComLinks(ctx, func(s *Service, tx pgx.Tx) error {
		a, err := obter(ctx, tx, id, false)
		if err != nil || a.Estado != "pendente" {
			return err
		}
		if comLinks {
			if err := s.prepararLinks(ctx, tx, a); err != nil {
				return err
			}
		}
		return anunciar(ctx, tx, a, eventos.AprovacaoSolicitada, nil)
	})
}

// Documento é o retrato do documento quando o limite barrou a execução: o que quem libera vê e o que precisa continuar igual.
type Documento struct {
	Tipo     Tipo      `json:"tipo"`
	Alvo     uuid.UUID `json:"alvo"`
	Versao   string    `json:"versao"` // a impressão digital da alçada (app_hash_aprovacao_v2)
	Total    string    `json:"total"`
	Desconto string    `json:"desconto"` // desconto médio em %, só na venda
}

// Retratar lê o retrato de agora; false quando o documento não existe ou está fora do alcance de quem olha.
func Retratar(ctx context.Context, tx pgx.Tx, tipo Tipo, id uuid.UUID) (Documento, bool, error) {
	a, err := carregarAlvo(ctx, tx, tipo, id)
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return Documento{}, false, nil
	}
	if err != nil {
		return Documento{}, false, err
	}
	d := Documento{Tipo: tipo, Alvo: id, Total: a.valor.StringFixed(2), Desconto: a.desconto.StringFixed(2)}
	if err := tx.QueryRow(ctx, `SELECT coalesce(encode(app_hash_aprovacao_v2($1, $2), 'hex'), '')`, string(tipo), id).Scan(&d.Versao); err != nil {
		return Documento{}, false, err
	}
	return d, true, nil
}

// ErrDocumentoMudou: o documento já não é o que foi barrado; liberar agora valeria para outra coisa.
var ErrDocumentoMudou = apperr.Conflict("O documento mudou depois da recusa: o agente precisa pedir novamente.")

// Conferir recusa quando o documento já não é o do retrato.
func (d Documento) Conferir(ctx context.Context, tx pgx.Tx) error {
	var versao string
	if err := tx.QueryRow(ctx, `SELECT coalesce(encode(app_hash_aprovacao_v2($1, $2), 'hex'), '')`, string(d.Tipo), d.Alvo).Scan(&versao); err != nil {
		return err
	}
	if versao != d.Versao {
		return ErrDocumentoMudou
	}
	return nil
}

type chaveRetratos struct{}

// ComRetratos faz a gravação liberada conferir, já com o documento travado, que ele é o que quem libera viu.
func ComRetratos(ctx context.Context, docs []Documento) context.Context {
	return context.WithValue(ctx, chaveRetratos{}, docs)
}

// ConferirRetrato é chamado pela gravação logo depois de travar o documento, antes de mudar qualquer coisa.
func ConferirRetrato(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	docs, _ := ctx.Value(chaveRetratos{}).([]Documento)
	for _, d := range docs {
		if d.Alvo == id {
			return d.Conferir(ctx, tx)
		}
	}
	return nil
}

// sqlAcimaDaProva: o valor passa do que alguma regra de venda da loja só libera com o código do autenticador.
const sqlAcimaDaProva = `EXISTS (SELECT 1 FROM alcada_regras r WHERE r.ativo AND r.tipo = 'venda' AND (r.loja_id IS NULL OR r.loja_id = p.loja_id)
	AND p.total > (r.fluxo->>'exige_stepup_acima')::numeric)`

// PresencialExigeProva diz se Presencial recusaria o código de gerente nesta venda (a decisão pede o autenticador de outra pessoa).
func PresencialExigeProva(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (bool, error) {
	if !Ativa(ctx, Venda) {
		return false, nil
	}
	var exige bool
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT `+sqlAcimaDaProva+` FROM pedidos p WHERE p.id = $1), false)`, pedido).Scan(&exige)
	return exige, err
}

type chaveSolicitante struct{}

type solicitante struct {
	usuario uuid.UUID
	nome    string
}

// ComSolicitante diz a Presencial quem pediu, quando quem está logado é o próprio gerente que libera (Q14).
func ComSolicitante(ctx context.Context, usuario uuid.UUID, nome string) context.Context {
	return context.WithValue(ctx, chaveSolicitante{}, solicitante{usuario, nome})
}
