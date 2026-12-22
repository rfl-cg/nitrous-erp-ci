package app_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// MCP-51: resumo_cadastros e eventos_cadastro chamam o mesmo Service.Resumo e Service.Eventos das rotas /{papel}/resumo e /{papel}/{id}/eventos:
// mesmos números, mesmo histórico, só com o que a empresa da chave tem, e a chave só de leitura basta.
func TestCadastrosPessoasMCP51ResumoEEventos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP51 Pessoas")
	outra, _ := h.empresa("MCP51 Outra")
	leitura := h.sessaoMCPNome(t, c, "Leitura MCP51", "mcp:read")
	agOutra, _ := novoAgente(t, h, outra, "Agente outra MCP51")

	cli := novoCliente(t, c, "Cliente MCP51", nil)
	novoCliente(t, c, "Cliente MCP51 dois", nil)
	expect(t, c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor MCP51", "razao_social": "Fornecedor MCP51 LTDA"}), 201)
	novoCliente(t, outra, "Cliente de outra empresa MCP51", nil)

	// resumo: o mesmo objeto da rota, por papel; a outra empresa não entra na conta
	for _, papel := range []struct{ nome, rota string }{{"cliente", "clientes"}, {"fornecedor", "fornecedores"}, {"transportadora", "transportadoras"}} {
		res, recusou := chamarOuRecusa(leitura, "resumo_cadastros", map[string]any{"papel": papel.nome})
		if recusou {
			t.Fatalf("resumo_cadastros %s: %s", papel.nome, textoMCP(res))
		}
		rota := c.do("GET", "/v1/"+papel.rota+"/resumo", nil)
		expect(t, rota, 200)
		var viaMCP, daRota map[string]any
		if err := json.Unmarshal([]byte(textoMCP(res)), &viaMCP); err != nil {
			t.Fatalf("resumo_cadastros %s não devolveu objeto: %s", papel.nome, textoMCP(res))
		}
		rota.JSON(&daRota)
		for _, k := range []string{"total", "novo", "em_dia", "a_vencer", "atrasado"} {
			if viaMCP[k] != daRota[k] {
				t.Errorf("resumo_cadastros %s: %s pelo MCP %v, pela rota %v", papel.nome, k, viaMCP[k], daRota[k])
			}
		}
	}
	res, _ := chamarOuRecusa(leitura, "resumo_cadastros", map[string]any{"papel": "cliente"})
	if !strings.Contains(textoMCP(res), `"total":2`) {
		t.Errorf("a empresa tem 2 clientes (a outra não conta): %s", textoMCP(res))
	}
	if res, recusou := chamarOuRecusa(leitura, "resumo_cadastros", map[string]any{"papel": "funcionario"}); !recusou {
		t.Errorf("papel que não é cadastro de pessoa deve ser recusado: %s", textoMCP(res))
	}

	// eventos: o mesmo histórico da rota; cadastro de outra empresa não existe para esta chave
	res, recusou := chamarOuRecusa(leitura, "eventos_cadastro", map[string]any{"papel": "cliente", "id": cli})
	if recusou {
		t.Fatalf("eventos_cadastro: %s", textoMCP(res))
	}
	if got, want := idsDe(t, res), idsDaRota(t, c, "/v1/clientes/"+cli+"/eventos"); len(got) == 0 || !mesmosIds(got, want) {
		t.Errorf("eventos_cadastro %v difere de GET /clientes/{id}/eventos %v", got, want)
	}
	if res, recusou := chamarOuRecusa(agOutra.s, "eventos_cadastro", map[string]any{"papel": "cliente", "id": cli}); !recusou {
		t.Errorf("a chave de outra empresa não pode ler o histórico deste cliente: %s", textoMCP(res))
	}
	if res, recusou := chamarOuRecusa(leitura, "eventos_cadastro", map[string]any{"papel": "cliente", "id": "nao-e-uuid"}); !recusou {
		t.Errorf("id inválido deve ser recusado: %s", textoMCP(res))
	}
}

// MCP-51: a permissão é a do service. Quem criou a chave sem cadastros.fornecedores.ver não lê o resumo nem o histórico de fornecedor pelo
// agente, mesmo com o escopo mcp:read (que só liga o que a pessoa já pode).
func TestCadastrosPessoasMCP51RespeitaPermissaoDeQuemCriouAChave(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP51 Permissao")
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial MCP51"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	forn := c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor Restrito MCP51", "razao_social": "Fornecedor Restrito MCP51 LTDA"})
	expect(t, forn, 201)
	restrito := usuarioComLojas(t, h, c, "Restrito MCP51", []string{"config.chaves_api", "cadastros.clientes.ver"}, []string{filial})
	ag, _ := novoAgente(t, h, restrito, "Agente restrito MCP51")

	if res, recusou := chamarOuRecusa(ag.s, "resumo_cadastros", map[string]any{"papel": "cliente"}); recusou {
		t.Errorf("com cadastros.clientes.ver o resumo de clientes deve abrir: %s", textoMCP(res))
	}
	if res, recusou := chamarOuRecusa(ag.s, "resumo_cadastros", map[string]any{"papel": "fornecedor"}); !recusou {
		t.Errorf("sem cadastros.fornecedores.ver o resumo de fornecedores deve ser recusado: %s", textoMCP(res))
	}
	if res, recusou := chamarOuRecusa(ag.s, "eventos_cadastro", map[string]any{"papel": "fornecedor", "id": forn.M()["id"].(string)}); !recusou {
		t.Errorf("sem cadastros.fornecedores.ver o histórico do fornecedor deve ser recusado: %s", textoMCP(res))
	}
}
