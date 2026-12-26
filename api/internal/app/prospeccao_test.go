package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const prospecURL = "/v1/campo/prospeccoes"

func entradaProspeccao(nome string, lng float64) map[string]any {
	return map[string]any{
		"id": uuid.NewString(), "nome": nome, "porte": "P", "bairro": "Centro",
		"lat": -12.97, "lng": lng, "foto": "data:image/jpeg;base64,/9j/",
	}
}

func TestProspeccaoColetiva(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Prospecção coletiva")
	vend, vendedorID := funcionarioComAcesso(t, h, x.admin, "Prospec Vendedor",
		[]string{"prospeccao.ver", "prospeccao.editar", "rotas.visitar", "cadastros.clientes.ver", "cadastros.clientes.criar"}, []string{x.lojaA})
	in := entradaProspeccao("Mercadinho Azul", -38.50)
	id := in["id"].(string)
	url := prospecURL + "/" + id

	expect(t, x.adminB.do("POST", prospecURL, in), 200)
	expect(t, x.adminB.do("POST", prospecURL, in), 200)
	l := vend.do("GET", prospecURL+"?bairro=Centro&sem_telefone=true&nunca_visitado=true&sem_dono=true", nil)
	expect(t, l, 200)
	if itens := l.M()["items"].([]any); len(itens) != 1 || itens[0].(map[string]any)["loja_id"] != x.lojaB {
		t.Fatalf("vendedor não viu a prospecção da outra loja: %s", l.Body)
	}
	expect(t, x.soA.do("GET", prospecURL, nil), 403)
	expect(t, vend.do("DELETE", url, nil), 403)
	expect(t, vend.do("POST", url+"/encaminhar", map[string]any{"vendedor_id": vendedorID}), 403)

	perto := entradaProspeccao("Vizinha", -38.5004)
	expect(t, vend.do("POST", prospecURL, perto), 422)
	perto["confirmar_duplicidade"] = true
	expect(t, vend.do("POST", prospecURL, perto), 200)
	expect(t, vend.do("POST", prospecURL, entradaProspeccao("Fora do raio", -38.501)), 200)
	r := x.admin.do("POST", url+"/encaminhar", map[string]any{"vendedor_id": vendedorID, "recado": "Apresente as opções."})
	expect(t, r, 200)
	rota := vend.do("GET", "/v1/campo/rota", nil)
	expect(t, rota, 200)
	dia := rota.M()["dias"].([]any)[0].(map[string]any)
	if dia["rota_id"] == nil || dia["rota_id"] != r.M()["rota_id"] || dia["prospeccoes"].([]any)[0].(map[string]any)["id"] != id {
		t.Fatalf("prospecção não entrou na rota: %s", rota.Body)
	}
	// rota cancelada: a prospecção fica com o vendedor e pode ser encaminhada de novo
	expect(t, x.admin.do("DELETE", "/v1/rotas-visita/"+r.M()["rota_id"].(string), nil), 204)
	if p := vend.do("GET", url, nil); p.M()["rota_id"] != nil || p.M()["vendedor_id"] != vendedorID {
		t.Fatalf("a prospecção deveria sair da rota cancelada e continuar com o vendedor: %s", p.Body)
	}
	r = x.admin.do("POST", url+"/encaminhar", map[string]any{"vendedor_id": vendedorID})
	expect(t, r, 200)

	expect(t, vend.do("POST", url+"/situacao", map[string]any{"acao": "visita"}), 204)
	inCliente := map[string]any{"nome": "Mercadinho Azul", "tipo_pessoa": "PJ"}
	c := vend.do("POST", url+"/cliente", inCliente)
	expect(t, c, 200)
	outro := vend.do("POST", url+"/cliente", inCliente)
	expect(t, outro, 200)
	cliente := c.M()["id"]
	if outro.M()["id"] != cliente || c.M()["vendedor_id"] != vendedorID {
		t.Fatalf("conversão não foi idempotente ou não ligou a carteira: %s %s", c.Body, outro.Body)
	}
	p := vend.do("GET", url, nil)
	expect(t, p, 200)
	if p.M()["cliente_id"] != cliente || len(p.M()["historico"].([]any)) != 5 {
		t.Fatalf("vínculo ou histórico incorreto: %s", p.Body)
	}
	urlPerto := prospecURL + "/" + perto["id"].(string)
	expect(t, vend.do("POST", urlPerto+"/situacao", map[string]any{"acao": "sem_interesse"}), 204)
	expect(t, vend.do("POST", urlPerto+"/situacao", map[string]any{"acao": "reaberta"}), 403)
	expect(t, x.admin.do("POST", urlPerto+"/situacao", map[string]any{"acao": "reaberta"}), 204)
	expect(t, x.admin.do("DELETE", urlPerto, nil), 204)
	expect(t, vend.do("GET", urlPerto, nil), 404)
}

func TestIsolamentoProspeccao(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Prospec isolada A")
	b, _ := h.empresa("Prospec isolada B")
	in := entradaProspeccao("Privada", -38.503)
	expect(t, a.do("POST", prospecURL, in), 200)
	url := prospecURL + "/" + in["id"].(string)
	expect(t, b.do("GET", url, nil), 404)
	expect(t, b.do("GET", url+"/foto", nil), 404)
	expect(t, b.do("DELETE", url, nil), 404)
	r := b.do("GET", prospecURL+"?sem_dono=true", nil)
	expect(t, r, 200)
	if r.M()["total"] != float64(0) {
		t.Fatalf("a lista vazou dados da outra empresa: %s", r.Body)
	}
	for _, tabela := range []string{"prospeccoes", "prospeccao_eventos"} {
		if n := contar(t, h, "SELECT count(*) FROM "+tabela+" WHERE tenant_id = (SELECT tenant_id FROM prospeccoes WHERE id = $1)", in["id"]); n != 1 {
			t.Fatalf("%s: esperava uma linha com RLS de superusuário, obtive %d", tabela, n)
		}
	}
}

func TestProspeccaoMCP(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Prospec MCP")
	in := entradaProspeccao("Prospecção para MCP", -38.5014)
	in["telefone"] = "71999990002"
	in["endereco"] = "Rua Teste Privada"
	expect(t, admin.do("POST", prospecURL, in), 200)
	for _, escrita := range []bool{false, true} {
		escopos := []string{"mcp:read"}
		if escrita {
			escopos = append(escopos, "mcp:write")
		}
		s := h.sessaoMCP(t, admin, escopos...)
		ctx := context.Background()
		lista, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_prospeccoes", Arguments: map[string]any{}})
		if err != nil || lista.IsError {
			t.Fatalf("listar: %v, %+v", err, lista)
		}
		txt := textoMCP(lista)
		if !strings.Contains(txt, "Prospecção para MCP") {
			t.Fatalf("faltou prospecção: %s", txt)
		}
		for _, privado := range []string{"71999990002", "Rua Teste Privada", "-38.5014"} {
			if strings.Contains(txt, privado) {
				t.Fatalf("MCP expôs %q: %s", privado, txt)
			}
		}
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "atualizar_situacao_prospeccao", Arguments: map[string]any{"id": in["id"], "acao": "visita"}})
		if err != nil || res.IsError == escrita {
			t.Fatalf("escopo de escrita = %v, retorno: %v %+v", escrita, err, res)
		}
	}
}
