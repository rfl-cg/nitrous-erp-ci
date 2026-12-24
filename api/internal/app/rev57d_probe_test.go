package app_test

// Sonda da revisão final do tetos-57. Só registra o que o servidor faz; não vai para o repositório.

import "testing"

func TestRev57dFinal(t *testing.T) {
	sit := func(t *testing.T, passo string, c *client, id string) {
		t.Helper()
		s := situacao57(t, c, "compra", id)
		ap, _ := s["aprovacao"].(map[string]any)
		t.Logf("SONDA %s: exigida=%v liberada=%v teto=%v de=%v negado=%v estado=%v resumo=%v", passo, s["exigida"], s["liberada"], s["teto"], s["teto_de"], s["teto_negado"] != nil, ap["estado"], ap["teto_resumo"] != nil)
	}
	rec := func(c *client, id string) resp {
		return c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true})
	}
	// S1/S2: A acima do próprio máximo lança e recebe com a aprovação pedida por B (B sem teto, e B com teto próprio).
	for n, capB := range []bool{false, true} {
		k := montar57(t, "Rev57d S "+[]string{"sem", "com"}[n], perms56Compra)
		expect(t, limites8(k.admin, "usuario", k.a.id, linha8(comprMes56, "valor", "100", "800")), 200)
		if capB {
			expect(t, limites8(k.admin, "usuario", k.b.id, linha8(comprMes56, "valor", "100", "2000")), 200)
		}
		k.modo(t, `{"compras":"ativo"}`)
		definirAlcada(t, k.admin, "compra", "100,00", true, nil)
		id := k.compraAberta(t, k.a.c, "90")
		r := pedirTeto57(k.b.c, "compra", id)
		expect(t, r, 201)
		t.Logf("SONDA S capB=%v pedido de B teto=%v resumo=%v", capB, r.M()["teto"], r.M()["teto_resumo"])
		expect(t, decidir57(k.admin, r.M()["id"].(string)), 200)
		x := k.lancar(k.a.c, id)
		t.Logf("SONDA S capB=%v A lança => %d %.220s", capB, x.Status, x.Body)
		x = rec(k.a.c, id)
		t.Logf("SONDA S capB=%v A recebe => %d %.220s", capB, x.Status, x.Body)
		x = rec(k.b.c, id)
		t.Logf("SONDA S capB=%v B recebe => %d %.220s", capB, x.Status, x.Body)
		t.Logf("SONDA S capB=%v consumo A=%d B=%d", capB, k.consumido(t, k.a.id, comprMes56), k.consumido(t, k.b.id, comprMes56))
	}
	// S3: A pediu quando cabia no máximo; o máximo baixou. O que B (sem teto) vê e consegue.
	k := montar57(t, "Rev57d T", perms56Compra)
	ve, _ := k.pessoa(t, "Ve57", []string{"estoque.compras.ver", "alcada.solicitar"})
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)
	definirAlcada(t, k.admin, "compra", "100,00", true, nil)
	id := k.compraAberta(t, k.a.c, "20")
	r := pedirTeto57(k.a.c, "compra", id)
	expect(t, r, 201)
	// S4: quem só solicita pede de novo o mesmo documento e recebe o pendente de outra pessoa
	x := pedirTeto57(ve, "compra", id)
	t.Logf("SONDA S4 quem só solicita pede => %d resumo=%v", x.Status, x.M()["teto_resumo"])
	k.teto(t, k.a.id, comprMes56, 100, 150)
	sit(t, "S3 B com pedido de A pendente", k.b.c, id)
	expect(t, k.admin.do("POST", "/v1/aprovacoes/"+r.M()["id"].(string)+"/rejeitar", map[string]any{"motivo": "não"}), 200)
	sit(t, "S3 B com pedido de A rejeitado", k.b.c, id)
	x = pedirTeto57(k.b.c, "compra", id)
	t.Logf("SONDA S3 B pede pela API => %d %.200s", x.Status, x.Body)
}
