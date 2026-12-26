package mcpserver

import (
	"context"
	"nitrous/api/internal/platform/num"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/db"
)

// Saídas e anotações comuns das ferramentas de opções auxiliares (MCP-02 em diante).

// escrita é a anotação das ferramentas que gravam sem apagar nada.
var escrita = &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}

// ItensOut embrulha uma lista: a saída de uma ferramenta MCP precisa ser um objeto.
type ItensOut[T any] struct {
	Itens []T `json:"itens"`
}

// AvisoTeto é o campo «aviso» das ferramentas cujo service corta a lista num teto fixo (db.TetoLista, ROB-25): vazio quando
// a lista veio completa. Entra embutido na saída.
type AvisoTeto struct {
	Aviso string `json:"aviso,omitempty" doc:"Presente quando a lista foi cortada no teto: refine os filtros" jsonschema:"Presente quando a lista foi cortada no teto: refine os filtros"`
}

// ItensComAvisoOut é o ItensOut das listas com teto fixo.
type ItensComAvisoOut[T any] struct {
	Itens []T `json:"itens"`
	AvisoTeto
}

// comAviso roda a chamada do service com um sinal de teto no contexto (db.TetoLista o preenche) e devolve junto o aviso de
// lista cortada: o par MCP do httpapi.ComTeto (mesmo texto de db.SinalTeto.Aviso).
func comAviso[T any](ctx context.Context, f func(context.Context) (T, error)) (T, AvisoTeto, error) {
	ctx, sinal := db.ComSinalTeto(ctx)
	v, err := f(ctx)
	return v, AvisoTeto{Aviso: sinal.Aviso()}, err
}

// ExcluidoOut é a resposta das exclusões de uma opção auxiliar.
type ExcluidoOut struct {
	Excluido bool   `json:"excluido"`
	ID       string `json:"id,omitempty"`
}

// AfetadosOut é a resposta de uma exclusão em massa.
type AfetadosOut struct {
	Afetados int `json:"afetados"`
}

// excluirAux repete o corpo comum das exclusões por id: valida o uuid, chama o service e devolve ExcluidoOut.
func excluirAux(id string, excluir func(uuid.UUID) error) (ExcluidoOut, error) {
	u, err := uid(id, "id")
	if err != nil {
		return ExcluidoOut{}, err
	}
	if err := excluir(u); err != nil {
		return ExcluidoOut{}, err
	}
	return ExcluidoOut{Excluido: true, ID: id}, nil
}
