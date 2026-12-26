package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/acesso"
)

type MeusLimitesIn struct {
	LojaID string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja em que a pessoa trabalha: com ela valem o padrão e o teto da loja. Vazio = sem loja"`
}

// addLimites (PERM-08): o agente só lê os limites de valor de quem o conectou (o que vale, o que foi configurado e a origem de cada número).
// Mudar limite de alguém é decisão do dono pela tela de grupos: o agente não se dá um limite maior (permissoes-v2 §21 e §23).
func addLimites(b *builder, d Deps) {
	b.em(acesso.IANucleo) // ferramenta de explicação (§23.8, regra 3): o agente lê o que a pessoa pode, sem módulo de negócio
	def(b, &mcp.Tool{Name: "meus_limites", Description: "Mostra os limites de valor de quem conectou o agente (a pessoa logada, ou o dono da chave de API): desconto no pedido, alçada de compra, de pagamento e de venda. Cada limite traz o valor livre, o teto, de onde vem (pessoa, grupo, loja, empresa), o que vale hoje pela regra atual e se a configuração nova já vale (módulo ativo) e, nos tetos do dia e do mês, quanto já foi usado (campo «usado»). Use antes de propor uma venda para não passar do limite. Com o crédito pré-autorizado ligado, «creditos» traz o que você ainda pode descontar acima do limite, até quando e para quem. Com o custo oculto para a pessoa, o teto de compras vem sem «usado», só com «tem_saldo». Só leitura; não exige permissão.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in MeusLimitesIn) (iam.AcessoLimitesEfetivos, error) {
			loja, err := uidPonteiro(in.LojaID, "loja_id")
			if err != nil {
				return iam.AcessoLimitesEfetivos{}, err
			}
			return d.IAM.MeusLimites(ctx, loja)
		})
}
