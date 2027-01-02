package aprovacao

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Q11: aprovação em lote só dos pedidos de compra, pagamento e venda com valor por item abaixo do que a empresa definiu (vazio, o
// padrão, deixa o lote desligado), com confirmação reforçada. Cada pedido é decidido e registrado sozinho, com as guardas de sempre.
// Ficam de fora a exportação (libera dados), a venda que libera limite do vendedor e os pedidos dos agentes (mcp_aprovacoes não tem
// valor, e é por eles que passam limites, permissões e notas).

// LoteAprovacaoInput é a confirmação do lote: os pedidos, a soma que a tela mostrou e a frase digitada.
type LoteAprovacaoInput struct {
	IDs         []uuid.UUID `json:"ids" minItems:"1" maxItems:"50" doc:"Os pedidos a aprovar"`
	Total       string      `json:"total" maxLength:"20" doc:"A soma dos valores dos pedidos, como a tela mostrou"`
	Confirmacao string      `json:"confirmacao" maxLength:"20" doc:"«APROVAR n», com n igual ao número de pedidos"`
}

// ItemDoLote é o desfecho de um pedido do lote.
type ItemDoLote struct {
	ID     uuid.UUID `json:"id"`
	Estado string    `json:"estado" doc:"Como o pedido ficou; vazio quando a decisão foi recusada"`
	Erro   string    `json:"erro" doc:"Por que não foi aprovado"`
}

type LoteAprovacao struct {
	Aprovadas int          `json:"aprovadas"`
	Itens     []ItemDoLote `json:"itens"`
}

// tetoDoLote é o valor por item da empresa; nil = lote desligado.
func tetoDoLote(ctx context.Context, tx pgx.Tx) (*decimal.Decimal, error) {
	var v string
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT aprovar_lote_abaixo::text FROM acesso_config), '')`).Scan(&v); err != nil || v == "" {
		return nil, err
	}
	d := num.DecOuZero(v)
	return &d, nil
}

// foraDoLote diz por que o pedido não entra no lote; vazio = entra.
func foraDoLote(ctx context.Context, tx pgx.Tx, a Aprovacao, teto decimal.Decimal) (string, error) {
	tipo := Tipo(a.Tipo)
	switch {
	case a.Estado != "pendente":
		return "Este pedido já foi decidido ou cancelado.", nil
	case !tipo.valido():
		return "Este pedido não entra em lote: decida um a um.", nil
	case a.Teto != "":
		return "Este pedido libera um teto: decida um a um.", nil
	}
	var prova bool
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT valor > (fluxo->>'exige_stepup_acima')::numeric FROM aprovacoes WHERE id = $1), false)`, a.ID).Scan(&prova); err != nil {
		return "", err
	}
	if prova {
		return "Este pedido pede o código do aplicativo autenticador: decida um a um.", nil
	}
	total, err := valorDoDocumento(ctx, tx, tipo, a.AlvoID, num.DecOuZero(a.Valor))
	if err != nil {
		return "", err
	}
	if !total.LessThan(teto) {
		return "O valor não fica abaixo do limite por item do lote (" + br.Reais(teto) + "): decida um a um.", nil
	}
	if tipo == Venda && a.usuarioID != nil {
		limite, err := excedeLimite(ctx, tx, tipo, a.AlvoID, *a.usuarioID)
		if err != nil {
			return "", err
		}
		if limite {
			return "Este pedido libera um limite do vendedor: decida um a um.", nil
		}
	}
	return "", nil
}

// marcarEmLote diz na lista quais pedidos podem entrar no lote; sem valor por item definido, nenhum.
func marcarEmLote(ctx context.Context, tx pgx.Tx, itens []Aprovacao) error {
	teto, err := tetoDoLote(ctx, tx)
	if err != nil || teto == nil {
		return err
	}
	for i := range itens {
		if !itens[i].PodeDecidir {
			continue
		}
		motivo, err := foraDoLote(ctx, tx, itens[i], *teto)
		if err != nil {
			return err
		}
		itens[i].EmLote = motivo == ""
	}
	return nil
}

// AprovarLote aprova os pedidos um a um. A confirmação é conferida antes de decidir qualquer um: a frase, a soma e se todos cabem no
// lote. Depois disso cada decisão vale por si (uma recusa não desfaz as outras) e volta no item.
func (s *Service) AprovarLote(ctx context.Context, in LoteAprovacaoInput) (LoteAprovacao, error) {
	out := LoteAprovacao{Itens: []ItemDoLote{}}
	if err := perms.RequireHumano(ctx, PermAprovar, "Somente um usuário conectado pode aprovar ou rejeitar. Chave de API e MCP não decidem."); err != nil {
		return out, err
	}
	n := len(in.IDs)
	f := apperr.Fields{}
	vistos := map[uuid.UUID]bool{}
	for _, id := range in.IDs {
		if vistos[id] {
			f.Add("ids", "Há um pedido repetido no lote.")
		}
		vistos[id] = true
	}
	if in.Confirmacao != fmt.Sprintf("APROVAR %d", n) {
		f.Add("confirmacao", fmt.Sprintf("Digite APROVAR %d para confirmar.", n))
	}
	total := num.Moeda(f, "total", in.Total)
	if err := f.Err(); err != nil {
		return out, err
	}
	var teto decimal.Decimal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		t, err := tetoDoLote(ctx, tx)
		if err != nil {
			return err
		}
		if t == nil {
			return apperr.Conflict("A aprovação em lote está desativada: a empresa não definiu o valor por item.")
		}
		teto = *t
		soma := decimal.Zero
		for i, id := range in.IDs {
			a, err := obter(ctx, tx, id, false)
			if err != nil {
				return err
			}
			if err := perms.RequireLoja(ctx, tx, a.LojaID); err != nil {
				return err
			}
			motivo, err := foraDoLote(ctx, tx, a, teto)
			if err != nil {
				return err
			}
			if motivo != "" {
				f.Add(fmt.Sprintf("ids.%d", i), motivo)
			}
			soma = soma.Add(num.DecOuZero(a.Valor))
		}
		if len(f) == 0 && !soma.Equal(total) {
			f.Add("total", "A soma dos pedidos mudou: confira a lista e confirme novamente.")
		}
		return f.Err()
	})
	if err != nil {
		return out, err
	}
	um := *s
	um.loteAbaixo = &teto // decidir confere de novo, com o pedido travado
	// conferido o lote, a queda da conexão de quem clicou não pode deixar metade decidida e o resto em erro
	ctx = context.WithoutCancel(ctx)
	for _, id := range in.IDs {
		item := ItemDoLote{ID: id}
		a, err := um.Aprovar(ctx, id, DecisaoInput{Motivo: fmt.Sprintf("Aprovada em lote (%d pedidos)", n)})
		switch e, ok := apperr.As(err); {
		case err == nil:
			item.Estado = a.Estado
			if a.Estado == "aprovada" {
				out.Aprovadas++
			}
		case ok:
			item.Erro = e.Msg
		default:
			slog.ErrorContext(ctx, "aprovações: falha no lote", "aprovacao", id, "erro", err)
			item.Erro = "Não foi possível aprovar este pedido: tente novamente."
		}
		out.Itens = append(out.Itens, item)
	}
	return out, nil
}
