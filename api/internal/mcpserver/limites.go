package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/acesso"
)

type MeusLimitesIn struct {
	LojaID string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja em que o usuário trabalha: aplicam-se o padrão e o teto da loja. Vazio: sem loja"`
}

// addLimites (PERM-08): o agente só lê os limites de valor de quem o conectou (o que vale, o que foi configurado e a origem de cada número).
// Mudar limite de alguém é decisão do dono pela tela de grupos: o agente não se dá um limite maior (permissoes-v2 §21 e §23).
func addLimites(b *builder, d Deps) {
	b.em(acesso.IANucleo) // ferramenta de explicação (§23.8, regra 3): o agente lê o que a pessoa pode, sem módulo de negócio
	def(b, &mcp.Tool{Name: "meus_limites", Description: "Mostra os limites de valor do usuário que conectou o agente (o usuário conectado ou o dono da chave de API): desconto no pedido, alçada de compra, de pagamento e de venda. Cada limite traz o valor livre, o teto, a origem (pessoa, grupo, loja, empresa), o valor vigente pela regra atual, se a configuração nova já se aplica (módulo ativo) e, nos tetos do dia e do mês, o valor já usado (campo «usado»). Use antes de propor uma venda para não exceder o limite. Com o crédito pré-autorizado ativado, «creditos» informa o desconto ainda disponível acima do limite, a validade e o cliente. Com o custo oculto para o usuário, o teto de compras é retornado sem «usado», apenas com «tem_saldo». Somente leitura; não exige permissão.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in MeusLimitesIn) (iam.AcessoLimitesEfetivos, error) {
			loja, err := uidPonteiro(in.LojaID, "loja_id")
			if err != nil {
				return iam.AcessoLimitesEfetivos{}, err
			}
			return d.IAM.MeusLimites(ctx, loja)
		})
}
