package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/consultas"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// MCP-60: consultar_cep chama o service da rota HTTP, com o consultor falso (nenhuma chamada à ViaCEP).
func TestConsultarCEPUsaOService(t *testing.T) {
	d := depsVazias()
	d.Consultas = consultas.New(true)
	_, defs := Build(d)
	var tool *ai.ToolDef
	for i := range defs {
		if defs[i].Tool.Name == "consultar_cep" {
			tool = &defs[i]
		}
	}
	if tool == nil {
		t.Fatal("consultar_cep não foi registrada")
	}
	if !tool.ReadOnly {
		t.Error("consultar_cep é leitura")
	}
	chave := func(ps []string) context.Context {
		return authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", Canal: "mcp", TenantID: uuid.New(), APIKeyID: uuid.New(), Perms: ps})
	}
	leitura := chave(perms.Escopos["mcp:read"])

	r, err := tool.Run(leitura, json.RawMessage(`{"cep":"44001-000"}`))
	if err != nil {
		t.Fatalf("mcp:read deveria consultar CEP: %v", err)
	}
	if c, ok := r.(consultas.CEP); !ok || c.CEP != "44001000" || c.Cidade != "Feira de Santana" || c.UF != "BA" {
		t.Errorf("endereço inesperado: %+v", r)
	}

	if _, err := tool.Run(leitura, json.RawMessage(`{"cep":"4400100"}`)); err == nil || !strings.Contains(err.Error(), "CEP deve ter 8 números.") {
		t.Errorf("CEP com 7 dígitos: %v", err)
	}

	quer := perms.Require(chave([]string{"agenda.ver"}), consultas.PermConsulta)
	if quer == nil {
		t.Fatal("agenda.ver não deveria permitir a consulta")
	}
	if _, err := tool.Run(chave([]string{"agenda.ver"}), json.RawMessage(`{"cep":"44001000"}`)); err == nil || err.Error() != erro(context.Background(), quer).Error() {
		t.Errorf("sem permissão de cadastro: %v", err)
	}
}
