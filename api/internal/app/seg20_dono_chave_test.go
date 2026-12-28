package app_test

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// grupoGanha acrescenta permissões ao grupo de acesso de nome dado e devolve o id dele.
func grupoGanha(t *testing.T, c *client, nome string, novas ...string) string {
	t.Helper()
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	for _, g := range grupos {
		if g["nome"] == nome {
			ps := g["permissoes"].([]any)
			for _, n := range novas {
				ps = append(ps, n)
			}
			expect(t, c.do("PUT", "/v1/grupos-acesso/"+g["id"].(string), map[string]any{"nome": nome, "permissoes": ps, "versao": g["versao"]}), 200)
			return g["id"].(string)
		}
	}
	t.Fatalf("grupo %q não encontrado", nome)
	return ""
}

// SEG-20: a chave de API vale as regras de venda do funcionário que a criou (Principal.DonoID): desconto máximo e
// regras REG-01. Sem código de gerente para a chave; criador sem funcionário segue como antes.
func TestChaveAPIValeRegrasDoCriador(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Dono da Chave")
	c := k.dono
	vend := grupoGanha(t, c, "Vendedor", "config.chaves_api")
	r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vera Chave", "email": "vera@dono.nitrous.test", "lojas": []string{k.loja},
		"desconto_max_pct": "5", "acesso": map[string]any{"permitir": true, "grupo_id": vend, "senha": "vendedor-123"}})
	expect(t, r, 201)
	vera := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Marta Gerente", "email": "marta@dono.nitrous.test", "lojas": []string{k.loja}, "codigo_gerente": "7070", "acesso": map[string]any{"permitir": false}}), 201)
	vc := login(t, h, "vera@dono.nitrous.test", "vendedor-123")

	// a chave de API só vale no MCP (a API HTTP a recusa com 401); as escritas de vendas executam na hora
	regrasMCP(t, c, false, map[string]string{"vendas_compras": "liberar"})
	kv, _ := novoAgente(t, h, vc, "Agente Vera", "mcp:write")
	criar := func(a *agenteMCP, corpo map[string]any, ok bool) *mcp.CallToolResult {
		t.Helper()
		res := a.chama("criar_orcamento", corpo)
		if res.IsError == ok {
			t.Fatalf("criar_orcamento %v: IsError=%v %s", corpo["itens"], res.IsError, textoMCP(res))
		}
		return res
	}
	corpo := func(desc, codigo string) map[string]any {
		m := map[string]any{"cliente_id": k.x.cliente, "data": "2026-11-08", "condicao": "avista",
			"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "2", "desconto": desc, "desconto_tipo": "percentual"}}}
		if codigo != "" {
			m["codigo_gerente"] = codigo
		}
		return m
	}
	// 10% acima do teto de 5% do criador: recusado com erro por campo; 4% passa
	if res := criar(kv, corpo("10", ""), false); !strings.Contains(textoMCP(res), "acima do seu limite") {
		t.Fatalf("esperava erro de desconto por campo: %s", textoMCP(res))
	}
	criar(kv, corpo("4", ""), true)
	// código de gerente não vale para a chave: o desconto segue recusado
	criar(kv, corpo("10", "7070"), false)

	// pedido mínimo do criador também vale para a chave
	expect(t, c.do("PUT", "/v1/funcionarios/"+vera+"/regras-venda", map[string]any{"pedido_minimo": "5000", "formas": []string{}, "tabelas": []string{}}), 200)
	criar(kv, corpo("0", ""), false)
	criar(kv, corpo("0", "7070"), false)

	// a sessão de quem criou a chave segue como antes (código de gerente libera)
	expect(t, vc.do("POST", "/v1/orcamentos", corpo("0", "7070")), 201)

	// criador sem funcionário (a dona da empresa): chave sem teto, como hoje
	kd, _ := novoAgente(t, h, c, "Agente dona", "mcp:write")
	criar(kd, corpo("10", ""), true)
}

// SEG-20: a chave só de leitura vê a comissão do funcionário do criador, e só a dele.
func TestChaveLeituraVeAPropriaComissao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao Chave Propria")
	f := montarComissoes(t, h, c)
	grupoGanha(t, c, "Vendedor", "config.chaves_api")
	kc, _ := novoAgente(t, h, f.anaC, "Leitura Ana", "mcp:read") // a chave só vale no MCP
	filtro := map[string]any{"de": "2020-03-01", "ate": "2020-03-31", "todas_as_lojas": true}
	res := kc.chama("relatorio_comissoes", filtro)
	if res.IsError || !strings.Contains(textoMCP(res), "Ana Lima") || strings.Contains(textoMCP(res), "Bruno Reis") {
		t.Fatalf("a chave devia ver só a comissão da Ana: %s", textoMCP(res))
	}
	filtro["vendedor_id"] = f.bruno
	if res := kc.chama("relatorio_comissoes", filtro); !res.IsError {
		t.Fatalf("a comissão do Bruno não é da Ana: %s", textoMCP(res))
	}
}

// SEG-20: grupo bloqueado na situação do documento: a chave de quem pertence ao grupo também não troca a situação.
func TestChaveAPIValeGrupoBloqueadoDoCriador(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Grupo Bloqueado Chave")
	c := k.dono
	vend := grupoGanha(t, c, "Vendedor", "config.chaves_api")
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vera Bloqueio", "email": "vera@bloqueio.nitrous.test", "lojas": []string{k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": vend, "senha": "vendedor-123"}}), 201)
	vc := login(t, h, "vera@bloqueio.nitrous.test", "vendedor-123")
	regrasMCP(t, c, false, map[string]string{"vendas_compras": "liberar"})
	kv, _ := novoAgente(t, h, vc, "Agente bloqueio", "mcp:write") // a chave só vale no MCP

	var sits []map[string]any
	c.do("GET", "/v1/situacoes-pedido?etapa=orcamento", nil).JSON(&sits)
	var atual, outra map[string]any
	for _, s := range sits {
		if s["padrao"] == true {
			atual = s
		} else if outra == nil {
			outra = s
		}
	}
	if atual == nil || outra == nil {
		t.Fatalf("situações de orçamento: %v", sits)
	}
	corpo := map[string]any{"cliente_id": k.x.cliente, "data": "2026-11-08", "condicao": "avista",
		"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "1"}}}
	r := c.do("POST", "/v1/orcamentos", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	trocar := func(situacao any) *mcp.CallToolResult {
		return kv.chama("alterar_situacao_pedido", map[string]any{"etapa": "orcamento", "id": id, "situacao_id": situacao})
	}
	corpo["situacao_id"] = outra["id"]
	// sem bloqueio a chave troca a situação (e volta)
	if res := trocar(outra["id"]); res.IsError {
		t.Fatalf("sem bloqueio a chave troca a situação: %s", textoMCP(res))
	}
	corpo["situacao_id"] = atual["id"]
	expect(t, c.do("PUT", "/v1/orcamentos/"+id, corpo), 200)

	salvarSituacao(t, c, "orcamento", atual, map[string]any{"grupos_bloqueados": []any{vend}})
	corpo["situacao_id"] = outra["id"]
	expect(t, vc.do("PUT", "/v1/orcamentos/"+id, corpo), 403)
	if res := trocar(outra["id"]); !res.IsError {
		t.Fatal("a chave de quem está no grupo bloqueado não troca a situação")
	}
	expect(t, c.do("PUT", "/v1/orcamentos/"+id, corpo), 200) // a dona (outro grupo) segue podendo
}
