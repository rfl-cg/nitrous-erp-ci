package app_test

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
)

// png1x1 é um PNG válido mínimo (o servidor confere a assinatura do arquivo, não o desenho).
var png1x1 = "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n"+strings.Repeat("x", 200)))

func TestAssinaturaPresencial(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Assinatura Presencial")
	outra, _ := h.empresa("Outra Assinatura Presencial")
	x := montarVendas(t, c)
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	loja := lojas[0]["id"].(string)
	novoUsuario := func(nome, email string, perms []string) *client {
		r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Grupo " + nome, "permissoes": perms})
		expect(t, r, 201)
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{loja},
			"acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "senha-forte-123"}}), 201)
		return login(t, h, email, "senha-forte-123")
	}
	vendedor := novoUsuario("Vendedor", "vendedor@presencial.nitrous.test", []string{"vendas.orcamentos.ver", "vendas.orcamentos.criar"})
	somenteVer := novoUsuario("Leitor", "leitor@presencial.nitrous.test", []string{"vendas.orcamentos.ver"})

	orc := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}}
	r := vendedor.do("POST", "/v1/orcamentos", orc)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	base := "/v1/orcamentos/" + id + "/assinatura-presencial"
	hashCli := strings.Repeat("a", 64)
	hashDoc := assinaturaDe(r)["hash_atual"].(string) // o que o aparelho mostrou e o cliente assinou
	corpo := map[string]any{"nome": "Mercado Serra", "imagem": png1x1, "hash_cliente": hashCli, "hash_esperado": hashDoc, "lat": -23.5505, "lng": -46.6333}

	// permissão e validação
	expect(t, somenteVer.do("POST", base, corpo), 403)
	for campo, ruim := range map[string]map[string]any{
		"imagem":        {"nome": "X", "hash_esperado": hashDoc, "imagem": "data:image/png;base64,AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		"lat":           {"nome": "X", "hash_esperado": hashDoc, "imagem": png1x1, "lat": 10.0},
		"hash_esperado": {"nome": "X", "imagem": png1x1},
	} {
		r = vendedor.do("POST", base, ruim)
		expect(t, r, 422)
		if campo != "hash_esperado" && !strings.Contains(string(r.Body), campo) { // campo obrigatório que falta vem sem o nome na resposta
			t.Fatalf("validação de %s: %s", campo, r.Body)
		}
	}
	expect(t, outra.do("POST", base, corpo), 404) // outra empresa não enxerga o documento

	// assina: vale como aceite do V-03, com o hash do documento de agora e as coordenadas
	r = vendedor.do("POST", base, corpo)
	expect(t, r, 200)
	a := r.M()
	if a["estado"] != "assinado" || a["tipo"] != "presencial" || a["tem_imagem"] != true || a["lat"] == nil || a["hash"] != a["hash_atual"] || len(a["hash"].(string)) != 64 {
		t.Fatalf("assinatura presencial: %v", a)
	}
	hash1 := a["hash"].(string)

	// repetir o mesmo envio (reenvio depois de falha de rede) não duplica
	r = vendedor.do("POST", base, corpo)
	expect(t, r, 200)
	if r.M()["versoes"].(float64) != 1 {
		t.Fatalf("reenvio duplicou: %v", r.M())
	}
	// outro traço para o mesmo documento: já foi assinado
	outro := map[string]any{"nome": "Mercado Serra", "imagem": png1x1, "hash_cliente": strings.Repeat("b", 64), "hash_esperado": hashDoc}
	expect(t, vendedor.do("POST", base, outro), 409)

	// o traço volta só para quem vê o pedido, na empresa certa
	r = vendedor.do("GET", base+"/imagem", nil)
	expect(t, r, 200)
	if r.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(string(r.Body), "\x89PNG") {
		t.Fatalf("imagem: %s %q", r.Header.Get("Content-Type"), r.Body[:8])
	}
	expect(t, outra.do("GET", base+"/imagem", nil), 404)
	expect(t, h.anon().do("GET", base+"/imagem", nil), 401)

	// o pedido mostra a assinatura; mudar itens ou valores marca «alterado» (mesmo hash do V-03)
	r = c.do("GET", "/v1/orcamentos/"+id, nil)
	expect(t, r, 200)
	ass := assinaturaDe(r)
	if ass["estado"] != "assinado" || ass["hash"] != hash1 || !strings.Contains(r.M()["observacoes"].(string), "[Assinado pelo cliente Mercado Serra") {
		t.Fatalf("pedido assinado: %v", ass)
	}
	edit := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "observacoes": r.M()["observacoes"], "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "3"}}}
	expect(t, c.do("PUT", "/v1/orcamentos/"+id, edit), 200)
	r = c.do("GET", "/v1/orcamentos/"+id, nil)
	if assinaturaDe(r)["estado"] != "alterado" {
		t.Fatalf("depois da edição: %v", assinaturaDe(r))
	}
	hash2 := assinaturaDe(r)["hash_atual"].(string)

	// o aparelho ainda tem a assinatura do documento antigo: reenviar com o hash velho é recusado (409), mesmo com o documento «alterado»
	expect(t, vendedor.do("POST", base, map[string]any{"nome": "Mercado Serra", "imagem": png1x1, "hash_cliente": strings.Repeat("c", 64), "hash_esperado": hashDoc}), 409)
	// assinar de novo o documento como ele está agora: a anterior vai para o histórico e a nova vale
	r = vendedor.do("POST", base, map[string]any{"nome": "Mercado Serra", "imagem": png1x1, "hash_cliente": strings.Repeat("c", 64), "hash_esperado": hash2})
	expect(t, r, 200)
	if a := r.M(); a["estado"] != "assinado" || a["hash"] != hash2 || a["versoes"].(float64) != 2 {
		t.Fatalf("nova assinatura depois de «alterado»: %v", a)
	}
	var vigentes, historico int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE substituida_em IS NULL), count(*) FILTER (WHERE substituida_em IS NOT NULL) FROM assinaturas WHERE pedido_id = $1`, id).Scan(&vigentes, &historico); err != nil || vigentes != 1 || historico != 1 {
		t.Fatalf("assinaturas vigentes %d, no histórico %d (%v)", vigentes, historico, err)
	}
	// o reenvio do mesmo traço novo continua não duplicando
	r = vendedor.do("POST", base, map[string]any{"nome": "Mercado Serra", "imagem": png1x1, "hash_cliente": strings.Repeat("c", 64), "hash_esperado": hash2})
	expect(t, r, 200)
	if r.M()["versoes"].(float64) != 2 {
		t.Fatalf("reenvio duplicou: %v", r.M())
	}
	// assinado e válido outra vez: um terceiro traço diferente é recusado
	expect(t, vendedor.do("POST", base, map[string]any{"nome": "Mercado Serra", "imagem": png1x1, "hash_cliente": strings.Repeat("d", 64), "hash_esperado": hash2}), 409)

	// um documento mudado entre a criação e o envio da assinatura: o servidor não assina «o que estiver lá»
	r = vendedor.do("POST", "/v1/orcamentos", orc)
	expect(t, r, 201)
	mudou, hashAntes := r.M()["id"].(string), assinaturaDe(r)["hash_atual"].(string)
	expect(t, c.do("PUT", "/v1/orcamentos/"+mudou, map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "9"}}}), 200)
	expect(t, vendedor.do("POST", "/v1/orcamentos/"+mudou+"/assinatura-presencial", map[string]any{"nome": "Mercado Serra", "imagem": png1x1, "hash_esperado": hashAntes}), 409)
	if n := c.do("GET", "/v1/orcamentos/"+mudou, nil); assinaturaDe(n)["tem_imagem"] != false {
		t.Fatalf("o 409 não pode gravar nada: %v", assinaturaDe(n))
	}

	// quem só cria assina o que ele mesmo criou; quem edita assina qualquer um
	outroVend := novoUsuario("Outro vendedor", "outro@presencial.nitrous.test", []string{"vendas.orcamentos.ver", "vendas.orcamentos.criar"})
	r = vendedor.do("POST", "/v1/orcamentos", orc)
	expect(t, r, 201)
	alheio, hashAlheio := r.M()["id"].(string), assinaturaDe(r)["hash_atual"].(string)
	expect(t, outroVend.do("POST", "/v1/orcamentos/"+alheio+"/assinatura-presencial", map[string]any{"nome": "X", "imagem": png1x1, "hash_esperado": hashAlheio}), 403)
	expect(t, c.do("POST", "/v1/orcamentos/"+alheio+"/assinatura-presencial", map[string]any{"nome": "X", "imagem": png1x1, "hash_esperado": hashAlheio}), 200)

	// a imagem só sai pela rota da etapa do documento: um orçamento não sai pela rota de vendas
	soVendas := novoUsuario("So vendas", "sovendas@presencial.nitrous.test", []string{"vendas.vendas.ver"})
	expect(t, soVendas.do("GET", "/v1/vendas/"+id+"/assinatura-presencial/imagem", nil), 404)
	expect(t, soVendas.do("GET", base+"/imagem", nil), 403)

	// o link público nunca expõe localização nem imagem
	tok := r.M()["token"].(string)
	r = h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil)
	expect(t, r, 200)
	if pa := assinaturaDe(r); pa["lat"] != nil || pa["lng"] != nil || pa["tem_imagem"] != false {
		t.Fatalf("link público vazou: %v", pa)
	}

	// sem localização (permissão negada): a assinatura vale do mesmo jeito
	r = vendedor.do("POST", "/v1/orcamentos", orc)
	expect(t, r, 201)
	r = vendedor.do("POST", "/v1/orcamentos/"+r.M()["id"].(string)+"/assinatura-presencial", map[string]any{"nome": "Mercado Serra", "imagem": png1x1, "hash_esperado": assinaturaDe(r)["hash_atual"]})
	expect(t, r, 200)
	if r.M()["estado"] != "assinado" || r.M()["lat"] != nil {
		t.Fatalf("sem localização: %v", r.M())
	}
}
