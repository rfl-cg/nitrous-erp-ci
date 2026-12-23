package aprovacao

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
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

// Desfazer cancela o pedido ou a aprovação dada num clique que não terminou. A aprovação já usada fica como está.
func (s *Service) Desfazer(ctx context.Context, id uuid.UUID, motivo string) error {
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
		return s.registrar(ctx, tx, a, eventos.AprovacaoCancelada, "cancelada", map[string]any{"motivo": motivo})
	})
}

// Avisar manda os links e anuncia o pedido que nasceu NaHora e ficou esperando mais uma pessoa.
func (s *Service) Avisar(ctx context.Context, id uuid.UUID) error {
	return s.txComLinks(ctx, func(s *Service, tx pgx.Tx) error {
		a, err := obter(ctx, tx, id, false)
		if err != nil || a.Estado != "pendente" {
			return err
		}
		if err := s.prepararLinks(ctx, tx, a); err != nil {
			return err
		}
		return anunciar(ctx, tx, a, eventos.AprovacaoSolicitada, nil)
	})
}

// PendenteDe devolve o pedido pendente do documento; Nil quando não há.
func PendenteDe(ctx context.Context, tx pgx.Tx, tipo Tipo, alvo uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM aprovacoes WHERE tipo = $1 AND alvo_id = $2 AND estado = 'pendente'`, string(tipo), alvo).Scan(&id)
	if err == pgx.ErrNoRows {
		return uuid.Nil, nil
	}
	return id, err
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
var ErrDocumentoMudou = apperr.Conflict("O documento mudou depois da recusa: o agente precisa pedir de novo.")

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
