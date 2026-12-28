package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/fiscal/notas"
)

// TEST-31 (seguimento): três ferramentas de leitura que nasceram depois da guarda e nenhum teste chamava.

func TestMCPLeituraMetasMdfeEPedidoDeArquivo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Leitura Nova")
	usuarioNoGrupo(t, h, c, "Vendedor Metas", []string{"cadastros.funcionarios.ver"})
	var l struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/funcionarios?q=Vendedor+Metas", nil).JSON(&l)
	if len(l.Items) != 1 {
		t.Fatalf("o vendedor de teste devia existir: %v", l.Items)
	}
	vid := l.Items[0]["id"].(string)
	ag, _ := novoAgente(t, h, c, "Agente leitura nova")

	// ver_metas_vendedor: devolve a ficha do vendedor e do mês pedidos; id malformado e vendedor inexistente são recusados
	r := ag.chama("ver_metas_vendedor", map[string]any{"vendedor_id": vid, "mes": "2026-11"})
	m, _ := r.StructuredContent.(map[string]any)
	if v, _ := m["vendedor"].(map[string]any); r.IsError || v["id"] != vid || m["mes"] != "2026-11" {
		t.Fatalf("ver_metas_vendedor devia trazer o vendedor e o mês pedidos: %s %v", textoMCP(r), m)
	}
	if r := ag.chama("ver_metas_vendedor", map[string]any{"vendedor_id": "xx", "mes": "2026-11"}); !r.IsError {
		t.Fatal("vendedor_id malformado deveria falhar")
	}
	if r := ag.chama("ver_metas_vendedor", map[string]any{"vendedor_id": uuid.NewString(), "mes": "2026-11"}); !r.IsError {
		t.Fatalf("vendedor inexistente deveria falhar: %s", textoMCP(r))
	}
	// outra empresa: o agente da B não lê as metas de um vendedor da A (o id é da A e não existe para ela)
	cb, _ := h.empresa("MCP Leitura Nova B")
	agB, _ := novoAgente(t, h, cb, "Agente leitura nova B")
	if r := agB.chama("ver_metas_vendedor", map[string]any{"vendedor_id": vid, "mes": "2026-11"}); !r.IsError {
		t.Fatalf("a empresa B não pode ler as metas de um vendedor da A: %s", textoMCP(r))
	} else if strings.Contains(textoMCP(r), "Vendedor Metas") {
		t.Fatalf("a recusa vazou o nome do vendedor da A: %s", textoMCP(r))
	}

	// consultar_mdfe_nao_encerrados: com o emissor simulado e nenhum manifesto, a lista é vazia e o resultado diz que é simulado
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true})
	r = ag.chama("consultar_mdfe_nao_encerrados", map[string]any{})
	m, _ = r.StructuredContent.(map[string]any)
	if itens, ok := m["itens"].([]any); r.IsError || !ok || len(itens) != 0 || m["simulado"] != true {
		t.Fatalf("empresa sem manifesto devia listar zero MDF-e (simulado): %s %v", textoMCP(r), m)
	}

	// ler_pedido_de_arquivo: base64 inválido e formato desconhecido são recusados antes de qualquer leitura
	if r := ag.chama("ler_pedido_de_arquivo", map[string]any{"arquivo_base64": "%%%"}); !r.IsError || !strings.Contains(textoMCP(r), "base64") {
		t.Fatalf("base64 inválido deveria ser recusado: %s", textoMCP(r))
	}
	if r := ag.chama("ler_pedido_de_arquivo", map[string]any{"arquivo_base64": "Zm9vYmFy"}); !r.IsError {
		t.Fatalf("formato desconhecido deveria ser recusado: %s", textoMCP(r))
	}
}
