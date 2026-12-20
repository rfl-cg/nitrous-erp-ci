package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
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

	// ver_metas_vendedor: lê as metas do mês de um vendedor da empresa; id malformado e vendedor inexistente são recusados
	if r := ag.chama("ver_metas_vendedor", map[string]any{"vendedor_id": vid, "mes": "2026-11"}); r.IsError {
		t.Fatalf("ver_metas_vendedor: %s", textoMCP(r))
	}
	if r := ag.chama("ver_metas_vendedor", map[string]any{"vendedor_id": "xx", "mes": "2026-11"}); !r.IsError {
		t.Fatal("vendedor_id malformado deveria falhar")
	}
	if r := ag.chama("ver_metas_vendedor", map[string]any{"vendedor_id": uuid.NewString(), "mes": "2026-11"}); !r.IsError {
		t.Fatalf("vendedor inexistente deveria falhar: %s", textoMCP(r))
	}

	// consultar_mdfe_nao_encerrados: sem manifesto na empresa, ou recusa com o motivo, ou devolve a lista vazia
	r := ag.chama("consultar_mdfe_nao_encerrados", map[string]any{})
	if !r.IsError {
		m, _ := r.StructuredContent.(map[string]any)
		if itens, _ := m["itens"].([]any); len(itens) != 0 {
			t.Fatalf("empresa sem manifesto não pode listar MDF-e: %v", m)
		}
	} else if textoMCP(r) == "" {
		t.Fatal("a recusa deveria dizer o motivo")
	}

	// ler_pedido_de_arquivo: base64 inválido e formato desconhecido são recusados antes de qualquer leitura
	if r := ag.chama("ler_pedido_de_arquivo", map[string]any{"arquivo_base64": "%%%"}); !r.IsError || !strings.Contains(textoMCP(r), "base64") {
		t.Fatalf("base64 inválido deveria ser recusado: %s", textoMCP(r))
	}
	if r := ag.chama("ler_pedido_de_arquivo", map[string]any{"arquivo_base64": "Zm9vYmFy"}); !r.IsError {
		t.Fatalf("formato desconhecido deveria ser recusado: %s", textoMCP(r))
	}
}
