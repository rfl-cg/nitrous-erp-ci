package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type ListarChequesIn struct {
	Busca     string `json:"busca,omitempty" jsonschema:"número, emitente, banco ou nome do cliente"`
	ClienteID string `json:"cliente_id,omitempty" jsonschema:"id do cliente"`
	Status    string `json:"status,omitempty" jsonschema:"em_carteira, depositado, compensado, devolvido ou repassado"`
	De        string `json:"de,omitempty" jsonschema:"bom para inicial AAAA-MM-DD"`
	Ate       string `json:"ate,omitempty" jsonschema:"bom para final AAAA-MM-DD"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (1 = primeira)"`
}

type DepositarChequeIn struct {
	ID                  string `json:"id" jsonschema:"id (uuid) do cheque"`
	ContaBancariaID     string `json:"conta_bancaria_id" jsonschema:"id da conta da empresa onde o cheque é depositado"`
	Data                string `json:"data,omitempty" jsonschema:"dia do depósito AAAA-MM-DD; vazio: hoje"`
	ConfirmarAntecipado bool   `json:"confirmar_antecipado,omitempty" jsonschema:"obrigatório para depositar antes do bom para"`
}

type DevolverChequeIn struct {
	ID     string `json:"id" jsonschema:"id (uuid) do cheque"`
	Motivo string `json:"motivo" jsonschema:"motivo da devolução (ex.: 11 sem fundos)"`
	Data   string `json:"data,omitempty" jsonschema:"dia da devolução AAAA-MM-DD; vazio: hoje"`
}

// addCheques (CHQ-01): o mesmo service do HTTP. Depositar e devolver gravam, então pela chave de API viram pedido de aprovação humana.
func addCheques(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	def(b, &mcp.Tool{Name: "listar_cheques", Description: "Lista os cheques recebidos (pré-datados) da loja: cliente, banco, número, emitente, valor, bom para e estado (em carteira, depositado, compensado, devolvido ou repassado), com a soma por estado. 25 por página, por bom para.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarChequesIn) (financeiro.PaginaCheques, error) {
			return d.Financeiro.ListarCheques(ctx, financeiro.FiltroCheques{Q: in.Busca, ClienteID: in.ClienteID, Status: in.Status, De: in.De, Ate: in.Ate, Page: in.Pagina})
		})
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "depositar_cheque", Description: "Deposita um cheque da carteira numa conta da empresa. Antes da data do bom para, exige confirmar_antecipado. A parcela só é baixada na compensação. Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao).", Annotations: escrita},
		func(ctx context.Context, in DepositarChequeIn) (financeiro.ChequeRecebido, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ChequeRecebido{}, err
			}
			conta, err := uid(in.ContaBancariaID, "conta_bancaria_id")
			if err != nil {
				return financeiro.ChequeRecebido{}, err
			}
			return d.Financeiro.DepositarCheque(ctx, id, financeiro.ChequeDepositarInput{ContaBancariaID: conta, Data: in.Data, ConfirmarAntecipado: in.ConfirmarAntecipado})
		})
	def(b, &mcp.Tool{Name: "devolver_cheque", Description: "Registra a devolução de um cheque: estorna a baixa da parcela (a baixa anterior permanece na trilha), reabre a parcela e avisa o cliente na venda. Requer escopo mcp:write; por padrão o pedido aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao).", Annotations: escrita},
		func(ctx context.Context, in DevolverChequeIn) (financeiro.ChequeRecebido, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ChequeRecebido{}, err
			}
			return d.Financeiro.DevolverCheque(ctx, id, financeiro.ChequeDevolverInput{Motivo: in.Motivo, Data: in.Data})
		})
}
