package vendas

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// AlvosLink é o LINK-01 do orçamento e da venda: vê quem vê o documento; gera e cancela quem pode enviá-lo (editar a etapa), na
// loja e no escopo de registro da pessoa.
func (s *Service) AlvosLink() []linkpublico.Alvo {
	alvo := func(etapa, caminho, rotulo string) linkpublico.Alvo {
		return linkpublico.Alvo{Nome: etapa, Caminho: caminho, Rotulo: rotulo, Tipo: linkpublico.Pedido,
			Conferir: func(ctx context.Context, tx pgx.Tx, id, _ uuid.UUID, escrita bool) (linkpublico.Conferido, error) {
				exige := perm(etapa, "ver")
				if escrita {
					exige = PermLink(etapa)
				}
				if err := perms.Require(ctx, exige); err != nil {
					return linkpublico.Conferido{}, err
				}
				p, err := obterPedido(ctx, tx, id, escrita)
				if err != nil {
					return linkpublico.Conferido{}, err
				}
				if etapa == Venda && p.Etapa != Venda || etapa == Orcamento && p.NumeroOrcamento == nil {
					return linkpublico.Conferido{}, apperr.NotFound(texto.Capitalizar(nomeEtapa(etapa)))
				}
				return linkpublico.Conferido{ID: id, Entidade: "pedido", EntidadeID: id, URL: s.link}, nil
			}}
	}
	return []linkpublico.Alvo{alvo(Orcamento, "/orcamentos/{id}", "orçamento"), alvo(Venda, "/vendas/{id}", "venda")}
}

// PermLink é quem gera e cancela o link do orçamento ou da venda: a mesma permissão de quem o envia.
func PermLink(etapa string) string { return perm(etapa, "editar") }
