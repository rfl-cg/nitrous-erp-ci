package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
)

// FIN-10: adiantamento a fornecedor. As duas ferramentas chamam o mesmo service da tela; a que move dinheiro entra na fila de aprovação humana.

type RegistrarAdiantamentoIn struct {
	Campos         financeiro.AdiantamentoInput `json:"campos" jsonschema:"fornecedor, valor, conta bancária (de saída do valor), forma de pagamento e, opcionalmente, data e observação"`
	IdempotencyKey string                       `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

type ConsultarAdiantamentosIn struct {
	FornecedorID string `json:"fornecedor_id,omitempty" jsonschema:"id (uuid) do fornecedor; vazio: todos"`
	Situacao     string `json:"situacao,omitempty" jsonschema:"ativo (com saldo), usado ou estornado; vazio: todos"`
	Pagina       int    `json:"pagina,omitempty" jsonschema:"página (1 = primeira)"`
}

func addAdiantamentos(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "registrar_adiantamento_fornecedor", Description: "Paga adiantado a um fornecedor: o valor é debitado da conta bancária e se torna crédito do fornecedor, que abate as próximas contas a pagar. Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao).", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in RegistrarAdiantamentoIn) (financeiro.Adiantamento, error) {
			ctx, err := idempotencia.ComChave(ctx, "mcp:registrar-adiantamento-fornecedor", in.IdempotencyKey, in.Campos)
			if err != nil {
				return financeiro.Adiantamento{}, err
			}
			return d.Financeiro.CriarAdiantamento(ctx, in.Campos)
		})
	def(b, &mcp.Tool{Name: "consultar_adiantamentos_fornecedor", Description: "Lista os adiantamentos pagos a fornecedores (valor, saldo que ainda abate contas a pagar, situação) e o saldo total. Com fornecedor_id, exibe apenas os dele.", Annotations: ro},
		func(ctx context.Context, in ConsultarAdiantamentosIn) (financeiro.PaginaAdiantamentos, error) {
			if _, err := uidOpcional(in.FornecedorID, "fornecedor_id"); err != nil {
				return financeiro.PaginaAdiantamentos{}, err
			}
			return d.Financeiro.ListarAdiantamentos(ctx, financeiro.FiltroAdiantamentos{FornecedorID: in.FornecedorID, Situacao: in.Situacao, Page: in.Pagina})
		})
}

// OE-29b: crédito do cliente. As ferramentas chamam o mesmo service da tela; a que move dinheiro (devolver) entra na fila de aprovação humana.

type CreditoClienteIn struct {
	ClienteID string `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente. Vazio: lista apenas os créditos com saldo, de todos os clientes"`
}

type DevolverAdiantamentoIn struct {
	CreditoID      string                           `json:"credito_id" jsonschema:"id (uuid) do crédito do cliente"`
	Campos         financeiro.DevolucaoCreditoInput `json:"campos" jsonschema:"valor (vazio: todo o saldo), data, conta e forma de pagamento"`
	IdempotencyKey string                           `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

type ExtratoCreditoClienteIn struct {
	ClienteID string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
}

type RegistrarAdiantamentoClienteIn struct {
	financeiro.AdiantamentoClienteInput
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

func addCreditoCliente(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "credito_cliente", Description: "Crédito do cliente (OE-29b): lista os adiantamentos e excedentes com o saldo de cada um. Sem cliente_id, só os que ainda têm saldo, com o saldo por cliente; com cliente_id, todos os créditos dele e o saldo total. Para o extrato (entradas, usos e estornos) use extrato_credito_cliente. Para usar o crédito, dê baixa na conta a receber com usar_credito=true (baixar_lancamento). Exige o acesso aos dados de crédito.", Annotations: ro},
		func(ctx context.Context, in CreditoClienteIn) (financeiro.PaginaCreditos, error) {
			return d.Financeiro.ListarCreditos(ctx, financeiro.FiltroCreditos{ClienteID: in.ClienteID, ComSaldo: in.ClienteID == ""})
		})
	def(b, &mcp.Tool{Name: "saldo_credito_cliente", Description: "Crédito que o cliente tem para pagar contas a receber, somando todas as lojas da empresa (apenas o total, sem detalhe). É o valor que baixar_lancamento com usar_credito=true pode usar.", Annotations: ro},
		func(ctx context.Context, in ExtratoCreditoClienteIn) (financeiro.SaldoCreditoCliente, error) {
			id, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return financeiro.SaldoCreditoCliente{}, err
			}
			return d.Financeiro.SaldoCreditoCliente(ctx, id)
		})
	def(b, &mcp.Tool{Name: "extrato_credito_cliente", Description: "Extrato do crédito de um cliente (OE-29b): entradas (adiantamento e excedente), usos em baixas, estornos e cancelamentos, com o saldo corrido e o saldo atual. Exige o acesso aos dados de crédito.", Annotations: ro},
		func(ctx context.Context, in ExtratoCreditoClienteIn) (financeiro.ExtratoCredito, error) {
			id, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return financeiro.ExtratoCredito{}, err
			}
			return d.Financeiro.ExtratoCreditoCliente(ctx, id)
		})
	def(b, &mcp.Tool{Name: "devolver_adiantamento_cliente", Description: "Devolve ao cliente, em dinheiro, o saldo restante de um adiantamento (credito_id vem de credito_cliente): sai da conta bancária (plano 2.3.2), reduz o saldo do crédito, respeita o fechamento do financeiro e entra na conciliação. Sem valor, devolve todo o saldo. Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao).", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}},
		func(ctx context.Context, in DevolverAdiantamentoIn) (financeiro.CreditoCliente, error) {
			id, err := uid(in.CreditoID, "credito_id")
			if err != nil {
				return financeiro.CreditoCliente{}, err
			}
			ctx, err = idempotencia.ComChave(ctx, "mcp:devolver-credito-"+in.CreditoID, in.IdempotencyKey, in.Campos)
			if err != nil {
				return financeiro.CreditoCliente{}, err
			}
			return d.Financeiro.DevolverCredito(ctx, id, in.Campos)
		})
	def(b, &mcp.Tool{Name: "registrar_adiantamento_cliente", Description: "Registra um adiantamento recebido do cliente: o valor entra na conta bancária e se torna crédito do cliente (não é receita; a receita nasce quando o crédito paga uma conta a receber, em baixar_lancamento com usar_credito). Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao).", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in RegistrarAdiantamentoClienteIn) (financeiro.CreditoCliente, error) {
			ctx, err := idempotencia.ComChave(ctx, "mcp:registrar-adiantamento-cliente", in.IdempotencyKey, in.AdiantamentoClienteInput)
			if err != nil {
				return financeiro.CreditoCliente{}, err
			}
			return d.Financeiro.RegistrarAdiantamento(ctx, in.AdiantamentoClienteInput)
		})
}
