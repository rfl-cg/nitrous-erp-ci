package mcpserver

import (
	"context"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
)

// MCP-51: leituras de Clientes, Fornecedores e Transportadoras que faltavam ao agente. As duas chamam os mesmos métodos do service
// que as rotas `/{papel}/resumo` e `/{papel}/{id}/eventos` (cadastros.Service.Resumo e .Eventos): a permissão é a do service
// (`cadastros.<papel>.ver`, que o mcp:read já leva) e o teto do histórico é o mesmo do HTTP (db.TetoLista, SEG-40).

// papelDe converte o papel recebido pelo agente (cliente, fornecedor ou transportadora) no do service.
func papelDe(s string) (cadastros.Papel, error) {
	if !slices.Contains(cadastros.Papeis, cadastros.Papel(s)) {
		return "", apperr.InvalidMsg("papel inválido: use cliente, fornecedor ou transportadora")
	}
	return cadastros.Papel(s), nil
}

type ResumoCadastrosIn struct {
	Papel string `json:"papel" jsonschema:"cliente, fornecedor ou transportadora"`
}

type EventosCadastroIn struct {
	Papel string `json:"papel" jsonschema:"cliente, fornecedor ou transportadora"`
	ID    string `json:"id" jsonschema:"id (uuid) do cadastro"`
}

func addCadastrosPessoas(b *builder, d Deps) {
	b.em(acesso.IACadastros)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "resumo_cadastros", Annotations: ro, Description: "Totais de clientes, fornecedores ou transportadoras (papel) por situação financeira: total, novos, em dia, a vencer e atrasados, como nos cartões do topo da lista. Exige cadastros.<papel>.ver; não salva nada."},
		func(ctx context.Context, in ResumoCadastrosIn) (cadastros.Resumo, error) {
			papel, err := papelDe(in.Papel)
			if err != nil {
				return cadastros.Resumo{}, err
			}
			return d.Cadastros.Resumo(ctx, papel)
		})
	def(b, &mcp.Tool{Name: "eventos_cadastro", Annotations: ro, Description: "Histórico de alterações de um cliente, fornecedor ou transportadora (criação, edições, situação para vender, exclusão), do mais recente ao mais antigo, com o responsável e o canal. Exige cadastros.<papel>.ver; não salva nada."},
		func(ctx context.Context, in EventosCadastroIn) (ItensComAvisoOut[audit.Evento], error) {
			papel, err := papelDe(in.Papel)
			if err != nil {
				return ItensComAvisoOut[audit.Evento]{}, err
			}
			id, err := uid(in.ID, "id")
			if err != nil {
				return ItensComAvisoOut[audit.Evento]{}, err
			}
			l, aviso, err := comAviso(ctx, func(ctx context.Context) ([]audit.Evento, error) { return d.Cadastros.Eventos(ctx, papel, id) })
			return ItensComAvisoOut[audit.Evento]{Itens: l, AvisoTeto: aviso}, err
		})
}
