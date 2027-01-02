package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
)

type ListarAprovacoesIn struct {
	Estado string `json:"estado,omitempty" jsonschema:"pendente, aprovada, rejeitada ou cancelada (vazio: todas)"`
	Tipo   string `json:"tipo,omitempty" jsonschema:"compra, pagamento ou venda"`
	AlvoID string `json:"alvo_id,omitempty" jsonschema:"id (uuid) da compra, da conta a pagar ou do pedido de venda"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	Decido bool   `json:"decido,omitempty" jsonschema:"apenas as pendentes que o usuário atual pode decidir; total é a quantidade delas"`
}

// ListarCreditosIn filtra os créditos pré-autorizados.
type ListarCreditosIn struct {
	FuncionarioID string `json:"funcionario_id,omitempty" jsonschema:"id (uuid) do vendedor (funcionário)"`
	Todos         bool   `json:"todos,omitempty" jsonschema:"inclui vencidos e revogados"`
	Pagina        int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

// CreditosOut é o interruptor e os créditos concedidos.
type CreditosOut struct {
	aprovacao.CreditoConfig
	aprovacao.CreditoPagina
}

// addAprovacoes (OE-19): agentes leem as aprovações e pedem a de uma compra ou pagamento; aprovar e rejeitar só a pessoa logada, na tela.
func addAprovacoes(b *builder, d Deps) {
	b.em(acesso.IASistema)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_aprovacoes", Description: "Lista as aprovações de compra, de pagamento e de venda acima da alçada (pendentes primeiro): objeto, valor, solicitante e decisão. Filtre por estado=pendente para ver o que espera aprovação. Aprovação e rejeição não são feitas por esta ferramenta: somente um usuário conectado decide, pela tela.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarAprovacoesIn) (aprovacao.AprovacaoPagina, error) {
			return d.Aprovacao.Listar(ctx, aprovacao.AprovacaoFiltro{Estado: in.Estado, Tipo: in.Tipo, AlvoID: in.AlvoID, Decido: in.Decido, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "listar_creditos_preautorizados", Description: "Lista o crédito de aprovação pré-autorizado dado aos vendedores («até R$ X de desconto acima do limite, até tal data», opcionalmente para um cliente ou loja): valor concedido, usado e disponível, se está suspenso (quem concedeu não pode mais aprovar o valor) e o motivo, e se o recurso está ativado. Conceder, revogar e ativar são feitos apenas por um usuário conectado, na tela. O vendedor vê o próprio saldo em meus_limites. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in ListarCreditosIn) (CreditosOut, error) {
			cfg, err := d.Aprovacao.ConfigCredito(ctx)
			if err != nil {
				return CreditosOut{}, err
			}
			situacao := "ativos"
			if in.Todos {
				situacao = "todos"
			}
			p, err := d.Aprovacao.Creditos(ctx, aprovacao.CreditoFiltro{ListParams: httpapi.ListParams{Page: in.Pagina}, FuncionarioID: in.FuncionarioID, Situacao: situacao})
			return CreditosOut{cfg, p}, err
		})
	def(b, &mcp.Tool{Name: "solicitar_aprovacao", Description: "Pede a aprovação de uma compra, de uma conta a pagar ou de uma venda (pedido) cujo valor ou desconto médio chegou à alçada (o lançamento da compra, a baixa do pagamento e a concretização da venda são recusados até a aprovação). Informe tipo (compra, pagamento ou venda), alvo_id e, se quiser, motivo. Quem tem a permissão aprova pela tela; quem pediu não aprova o próprio pedido. Se atualizar uma compra lançada ou uma venda concretizada for recusado por mudar fornecedor, cliente ou itens, chame com alteracao=true e, depois de aprovada, salve a mesma alteração. Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in SolicitarAprovacaoIn) (aprovacao.Aprovacao, error) {
			id, err := uid(in.AlvoID, "alvo_id")
			if err != nil {
				return aprovacao.Aprovacao{}, err
			}
			return d.Aprovacao.Solicitar(ctx, aprovacao.SolicitarAprovacaoInput{Tipo: in.Tipo, AlvoID: id, Motivo: in.Motivo, Valor: in.Valor, Alteracao: in.Alteracao})
		})
	def(b, &mcp.Tool{Name: "situacao_aprovacao", Description: "Diz se uma compra, uma conta a pagar ou uma venda (pedido) precisa de aprovação pela alçada e a situação atual: valor, limite da regra, se a aprovação é exigida, a última aprovação pedida e se já está liberada. Consulte antes de solicitar_aprovacao ou de lançar a compra, baixar o pagamento ou concretizar a venda. Não altera dados.", Annotations: ro},
		func(ctx context.Context, in SituacaoAprovacaoIn) (aprovacao.AprovacaoSituacao, error) {
			id, err := uid(in.AlvoID, "alvo_id")
			if err != nil {
				return aprovacao.AprovacaoSituacao{}, err
			}
			return d.Aprovacao.Situacao(ctx, aprovacao.Tipo(in.Tipo), id)
		})
	def(b, &mcp.Tool{Name: "obter_alcada", Description: "Lê as regras de alçada da empresa e das lojas a que a chave tem acesso: por tipo (compra, pagamento, venda), o valor a partir do qual é preciso aprovação, o desconto médio máximo na venda e se a regra está ativada. A alçada é definida ou removida apenas por um usuário conectado, na tela: o agente não altera a regra que o governa.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (AlcadaOut, error) {
			l, err := d.Aprovacao.Regras(ctx)
			if err != nil {
				return AlcadaOut{}, err
			}
			sub, err := d.Aprovacao.Substitutos(ctx)
			return AlcadaOut{Regras: l, Substitutos: sub}, err
		})
}

type SituacaoAprovacaoIn struct {
	Tipo   string `json:"tipo" jsonschema:"compra, pagamento ou venda"`
	AlvoID string `json:"alvo_id" jsonschema:"id (uuid) da compra, da conta a pagar ou do pedido de venda"`
}

type AlcadaOut struct {
	Regras      []aprovacao.AlcadaRegra `json:"regras"`
	Substitutos []aprovacao.Substituto  `json:"substitutos"`
}

type SolicitarAprovacaoIn struct {
	Tipo   string `json:"tipo" jsonschema:"compra, pagamento ou venda"`
	AlvoID string `json:"alvo_id" jsonschema:"id (uuid) da compra, da conta a pagar ou do pedido de venda"`
	Motivo string `json:"motivo,omitempty" jsonschema:"por que a ação precisa de aprovação, em texto livre"`
	Valor  string `json:"valor,omitempty" jsonschema:"só pagamento: o desembolso previsto com juros, multa e tarifa, se exceder o total da conta"`
	// edicao-58
	Alteracao bool `json:"alteracao,omitempty" jsonschema:"aprovar a alteração que acabou de ser recusada (compra lançada ou venda concretizada); depois de aprovada, salve a mesma alteração"`
}
