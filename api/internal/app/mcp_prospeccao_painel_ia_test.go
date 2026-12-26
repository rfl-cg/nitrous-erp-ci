package app_test

import (
	"strings"
	"testing"
)

// MCP-07a: ferramentas novas de Prospecção, Painel e IA, no mesmo service das rotas HTTP.

func TestMCPProspeccaoFichaProximasEConversao(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "MCP Prospecção 07a")
	_, vendedorID := funcionarioComAcesso(t, h, x.admin, "Vendedor 07a",
		[]string{"prospeccao.ver", "prospeccao.editar", "rotas.visitar", "cadastros.clientes.ver", "cadastros.clientes.criar"}, []string{x.lojaA})
	regrasMCP(t, x.admin, true, map[string]string{"cadastros": "liberar"})
	ag, _ := novoAgente(t, h, x.admin, "Agente prospecção")

	in := entradaProspeccao("Padaria 07a", -38.6001)
	in["telefone"] = "71988887777"
	in["endereco"] = "Rua Sigilosa 07a"
	expect(t, x.admin.do("POST", prospecURL, in), 200)
	id := in["id"].(string)
	expect(t, x.admin.do("POST", prospecURL+"/"+id+"/encaminhar", map[string]any{"vendedor_id": vendedorID}), 200)

	// ficha: sem telefone, endereço e coordenadas; com histórico
	ficha := ag.chama("ver_prospeccao", map[string]any{"id": id})
	txt := textoMCP(ficha)
	if ficha.IsError || !strings.Contains(txt, "Padaria 07a") || !strings.Contains(txt, "encaminhada") {
		t.Fatalf("ver_prospeccao: %s", txt)
	}
	for _, privado := range []string{"71988887777", "Rua Sigilosa 07a", "-38.6001", "-12.97"} {
		if strings.Contains(txt, privado) {
			t.Fatalf("ver_prospeccao expôs %q: %s", privado, txt)
		}
	}
	if r := ag.chama("ver_prospeccao", map[string]any{"id": "nao-e-uuid"}); !r.IsError {
		t.Fatal("id inválido deveria ser recusado")
	}

	// próximas: acha a prospecção a menos de 50 m e nada longe dela
	perto := mapaMCP(t, ag, "prospeccoes_proximas", map[string]any{"lat": -12.97, "lng": -38.6001})
	if l, _ := perto["itens"].([]any); len(l) != 1 {
		t.Fatalf("prospeccoes_proximas perto: %v", perto)
	}
	longe := mapaMCP(t, ag, "prospeccoes_proximas", map[string]any{"lat": -12.5, "lng": -38.0})
	if l, _ := longe["itens"].([]any); len(l) != 0 {
		t.Fatalf("prospeccoes_proximas longe: %v", longe)
	}
	if r := ag.chama("prospeccoes_proximas", map[string]any{"lat": 0, "lng": 0}); !r.IsError {
		t.Fatal("ponto 0,0 deveria ser recusado")
	}

	// conversão (classe «cadastros» em «liberar», sem aprovação obrigatória): cria o cliente na carteira do vendedor,
	// repetir devolve o mesmo, e a rota HTTP vê o vínculo
	cli := mapaMCP(t, ag, "converter_prospeccao_em_cliente", map[string]any{"id": id, "cliente": map[string]any{"nome": "Padaria 07a", "tipo_pessoa": "PJ"}})
	if cli["id"] == nil || cli["vendedor_id"] != vendedorID {
		t.Fatalf("converter: %v", cli)
	}
	de := x.admin.do("GET", prospecURL+"/"+id, nil)
	expect(t, de, 200)
	if de.M()["cliente_id"] != cli["id"] {
		t.Fatalf("a rota HTTP deveria ver o cliente criado pelo MCP: %s", de.Body)
	}
	again := mapaMCP(t, ag, "converter_prospeccao_em_cliente", map[string]any{"id": id, "cliente": map[string]any{"nome": "Padaria 07a", "tipo_pessoa": "PJ"}})
	if again["id"] != cli["id"] {
		t.Fatalf("converter de novo deveria devolver o mesmo cliente: %v", again)
	}
	if r := ag.chama("converter_prospeccao_em_cliente", map[string]any{"id": "00000000-0000-0000-0000-000000000000", "cliente": map[string]any{"nome": "X", "tipo_pessoa": "PF"}}); !r.IsError {
		t.Fatal("prospecção inexistente deveria falhar")
	}
}

func TestMCPProspeccaoIsolamento(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("MCP Prospecção Iso A")
	b, _ := h.empresa("MCP Prospecção Iso B")
	in := entradaProspeccao("Só da A", -38.6002)
	expect(t, a.do("POST", prospecURL, in), 200)
	id := in["id"].(string)
	regrasMCP(t, b, true, map[string]string{"cadastros": "liberar"})
	agB, _ := novoAgente(t, h, b, "Agente B")

	if r := agB.chama("ver_prospeccao", map[string]any{"id": id}); !r.IsError {
		t.Fatalf("a empresa B não pode ver a ficha da A: %s", textoMCP(r))
	}
	prox := mapaMCP(t, agB, "prospeccoes_proximas", map[string]any{"lat": -12.97, "lng": -38.6002})
	if l, _ := prox["itens"].([]any); len(l) != 0 {
		t.Fatalf("prospeccoes_proximas vazou a prospecção da outra empresa: %v", prox)
	}
	if _, e := aprovada(t, b, agB, "converter_prospeccao_em_cliente", map[string]any{"id": id, "cliente": map[string]any{"nome": "Roubo", "tipo_pessoa": "PF"}}); e == "" {
		t.Fatal("a empresa B não pode converter a prospecção da A")
	}
	if n := contar(t, h, "SELECT count(*) FROM prospeccoes WHERE id = $1 AND cliente_id IS NOT NULL", id); n != 0 {
		t.Fatal("a prospecção da A foi convertida pela B")
	}
}

func TestMCPPainelEIALeituras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Painel IA 07a")
	ag, _ := novoAgente(t, h, c, "Agente painel")

	mod := mapaMCP(t, ag, "modelos_painel", map[string]any{})
	if l, _ := mod["modelos"].([]any); len(l) == 0 {
		t.Fatalf("modelos_painel: %v", mod)
	}
	ini := mapaMCP(t, ag, "painel_inicial", map[string]any{})
	if ini["origem"] == nil {
		t.Fatalf("painel_inicial: %v", ini)
	}
	imp := mapaMCP(t, ag, "implantacao_painel", map[string]any{})
	if imp["total"] == nil {
		t.Fatalf("implantacao_painel: %v", imp)
	}
	prov := mapaMCP(t, ag, "listar_provedores_ia", map[string]any{})
	if l, _ := prov["itens"].([]any); len(l) == 0 {
		t.Fatalf("listar_provedores_ia: %v", prov)
	}
	for _, p := range prov["itens"].([]any) {
		for k := range p.(map[string]any) {
			if strings.Contains(strings.ToLower(k), "chave") || strings.Contains(strings.ToLower(k), "key") {
				t.Fatalf("listar_provedores_ia não pode expor chave: %v", p)
			}
		}
	}
}
