package mcpserver

import (
	"context"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

// A leitura inclui ips. Alterar acesso continua exigindo as permissões administrativas atuais;
// os escopos OAuth/MCP não ganham permissões novas por causa desta ferramenta.
func registrarFuncionarioIP(b *builder, d Deps) {
	b.em(acesso.IACadastros)
	def(b, &mcp.Tool{Name: "ver_funcionario", Description: "Consulta o cadastro completo do funcionário, incluindo IPs e faixas CIDR permitidos.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, in struct {
		ID uuid.UUID `json:"id" jsonschema:"id (uuid) do funcionário"`
	}) (cadastros.Funcionario, error) {
		return d.Cadastros.ObterFuncionario(ctx, in.ID)
	})

	// REG-01: regras de venda por funcionário, sobre o mesmo service do HTTP.
	def(b, &mcp.Tool{Name: "obter_regras_venda_funcionario", Description: "Regras de venda do funcionário: pedido mínimo, preço travado, máximo de parcelas, formas de pagamento e tabelas de preço permitidas (vazio = sem regra) e o teto de desconto.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, in struct {
		ID uuid.UUID `json:"id" jsonschema:"id (uuid) do funcionário"`
	}) (cadastros.RegrasVenda, error) {
		return d.Cadastros.ObterRegrasVenda(ctx, in.ID)
	})
	def(b, &mcp.Tool{Name: "definir_regras_venda_funcionario", Description: "Define (substitui) as regras de venda do funcionário. Campos vazios desligam a regra. Requer escopo mcp:write e a permissão de editar funcionário; passa pela aprovação humana.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}}, func(ctx context.Context, in struct {
		ID           uuid.UUID   `json:"id" jsonschema:"id (uuid) do funcionário"`
		PedidoMinimo *string     `json:"pedido_minimo,omitempty" doc:"Valor mínimo do pedido em R$; vazio = sem mínimo" jsonschema:"Valor mínimo do pedido em R$; vazio = sem mínimo"`
		PrecoTravado bool        `json:"preco_travado,omitempty" jsonschema:"true: o vendedor não muda o preço de lista"`
		MaxParcelas  *int        `json:"max_parcelas,omitempty" minimum:"1" maximum:"120" doc:"Vazio = sem limite" jsonschema:"Vazio = sem limite"`
		Formas       []uuid.UUID `json:"formas,omitempty" maxItems:"500" doc:"Formas de pagamento permitidas; vazio = todas" jsonschema:"Formas de pagamento permitidas; vazio = todas"`
		Tabelas      []uuid.UUID `json:"tabelas,omitempty" maxItems:"500" doc:"Tabelas de preço permitidas; vazio = todas" jsonschema:"Tabelas de preço permitidas; vazio = todas"`
	}) (cadastros.RegrasVenda, error) {
		return d.Cadastros.SalvarRegrasVenda(ctx, in.ID, cadastros.RegrasVenda{PedidoMinimo: in.PedidoMinimo, PrecoTravado: in.PrecoTravado,
			MaxParcelas: in.MaxParcelas, Formas: in.Formas, Tabelas: in.Tabelas})
	})
}
