package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/cobranca"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type RegistrarContatoCobrancaIn struct {
	LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da conta a receber"`
	Canal        string `json:"canal" jsonschema:"whatsapp_manual (o usuário abriu o link do WhatsApp e enviou a mensagem) ou manual (ligação, visita…)"`
	Observacao   string `json:"observacao,omitempty" jsonschema:"o que foi combinado, até 300 caracteres"`
}

type EncargosIn struct {
	LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da conta a receber"`
	Data         string `json:"data,omitempty" jsonschema:"dia do pagamento (AAAA-MM-DD); vazio: hoje"`
	Valor        string `json:"valor,omitempty" jsonschema:"valor da conta que seria pago; vazio: o saldo"`
}

type ContaCobrancaIn struct {
	LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da conta a receber"`
}

func init() {
	// Id malformado é recusado antes de abrir o pedido de aprovação (o mesmo molde de acoes_massa.go).
	validacaoExtra["registrar_contato_cobranca"] = func(raw json.RawMessage) error {
		var in struct {
			LancamentoID string `json:"lancamento_id"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, err := uid(in.LancamentoID, "lancamento_id")
		return err
	}
}

// addCobranca: consulta da régua e dos encargos (OE-17) e a anotação de um contato já feito (MCP-38). Ligar ou mudar a régua dispara e-mails reais a clientes (regra 9) e fica na tela de Configurações.
func addCobranca(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "ler_regua_cobranca", Description: "Mostra a política de multa e juros de atraso de cada loja (percentuais, carência, teto) e os passos da régua de cobrança (dias em relação ao vencimento, assunto e texto). Não altera nada.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (cobranca.ConfigCobranca, error) { return d.Cobranca.Ler(ctx) })
	def(b, &mcp.Tool{Name: "calcular_encargos_atraso", Description: "Calcula a multa e os juros de atraso (pro rata die, política da loja) de pagar uma conta a receber numa data. É o mesmo valor sugerido na baixa.", Annotations: ro},
		func(ctx context.Context, in EncargosIn) (cobranca.Encargos, error) {
			id, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return cobranca.Encargos{}, err
			}
			return d.Cobranca.Encargos(ctx, id, in.Data, in.Valor)
		})
	def(b, &mcp.Tool{Name: "ver_cobranca_conta", Description: "Mostra a cobrança de uma conta a receber: encargos de hoje, se o cliente optou por sair da cobrança automática, o histórico de lembretes e contatos, a mensagem sugerida e o link do WhatsApp (envio manual).", Annotations: ro},
		func(ctx context.Context, in ContaCobrancaIn) (cobranca.CobrancaConta, error) {
			id, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return cobranca.CobrancaConta{}, err
			}
			return d.Cobranca.Conta(ctx, id)
		})
	def(b, &mcp.Tool{Name: "registrar_contato_cobranca", Description: "Registra no histórico de uma conta a receber que o cliente já foi cobrado (ligação, visita ou mensagem pelo WhatsApp). Apenas registra: não envia nenhuma mensagem nem ativa a régua. Informe lancamento_id, canal (whatsapp_manual ou manual) e, opcionalmente, observacao. Exige financeiro.receber.cobrar ou financeiro.receber.editar e escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in RegistrarContatoCobrancaIn) (cobranca.Envio, error) {
			id, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return cobranca.Envio{}, err
			}
			return d.Cobranca.RegistrarContato(ctx, id, cobranca.EntradaContato{Canal: in.Canal, Observacao: in.Observacao})
		})
}
