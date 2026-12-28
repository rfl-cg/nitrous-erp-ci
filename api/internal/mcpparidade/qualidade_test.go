package mcpparidade

import (
	"context"
	"sort"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/app"
	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
)

// montar constrói a API (sem banco) e lista as ferramentas do /mcp por um cliente MCP em memória, como um agente as vê.
func montar(t testing.TB) (*app.App, []*mcp.Tool) {
	t.Helper()
	a := app.New(config.Load(), &db.DB{})
	srv, _ := mcpserver.Build(a.MCPDeps)
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "paridade"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	var tools []*mcp.Tool
	for tl, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		tools = append(tools, tl)
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	return a, tools
}
