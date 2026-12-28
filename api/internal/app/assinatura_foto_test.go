package app_test

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"nitrous/api/internal/platform/fotocampo"
)

// LX-11: foto da fachada junto da assinatura presencial. Opcional, mesmo teto da foto do check-in, visível só para quem vê o pedido,
// apagada em 12 meses e na anonimização do cliente.
func TestAssinaturaPresencialFoto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Foto Fachada")
	outra, _ := h.empresa("Outra Foto Fachada")
	x := montarVendas(t, c)
	semPermissao, _ := usuarioNoGrupo(t, h, c, "Sem orçamentos", []string{"vendas.vendas.ver"})

	cliente := x.cliente
	assinar := func(extra map[string]any) (string, resp) {
		r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
		expect(t, r, 201)
		id := r.M()["id"].(string)
		corpo := map[string]any{"nome": "Mercado Serra", "imagem": png1x1, "hash_cliente": strings.Repeat("a", 64), "hash_esperado": assinaturaDe(r)["hash_atual"]}
		for k, v := range extra {
			corpo[k] = v
		}
		return id, c.do("POST", "/v1/orcamentos/"+id+"/assinatura-presencial", corpo)
	}

	// foto ruim recusa o envio inteiro: nada é gravado
	grande := fotocampo.PrefixoJPEG + base64.StdEncoding.EncodeToString([]byte("\xff\xd8\xff"+strings.Repeat("f", fotocampo.MaxBytes)))
	for nome, ruim := range map[string]string{"png": png1x1, "grande": grande, "lixo": fotocampo.PrefixoJPEG + "!!!"} {
		id, r := assinar(map[string]any{"foto": ruim})
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "foto") {
			t.Fatalf("%s: %s", nome, r.Body)
		}
		if n := h.sysInt(t, `SELECT count(*) FROM assinaturas WHERE pedido_id = $1`, id); n != 0 {
			t.Fatalf("%s: gravou com foto ruim", nome)
		}
	}

	// sem foto, como sempre
	semFoto, r := assinar(nil)
	expect(t, r, 200)
	if r.M()["tem_foto"] != false || r.M()["tem_imagem"] != true {
		t.Fatalf("sem foto: %v", r.M())
	}
	expect(t, c.do("GET", "/v1/orcamentos/"+semFoto+"/assinatura-presencial/foto", nil), 404)

	id, r := assinar(map[string]any{"foto": jpegMini})
	expect(t, r, 200)
	if r.M()["tem_foto"] != true {
		t.Fatalf("com foto: %v", r.M())
	}
	rota := "/v1/orcamentos/" + id + "/assinatura-presencial/foto"
	f := c.do("GET", rota, nil)
	expect(t, f, 200)
	if f.Header.Get("Content-Type") != "image/jpeg" || !strings.HasPrefix(string(f.Body), "\xff\xd8\xff") {
		t.Fatalf("foto: %s", f.Header.Get("Content-Type"))
	}
	expect(t, outra.do("GET", rota, nil), 404)
	expect(t, h.anon().do("GET", rota, nil), 401)
	expect(t, semPermissao.do("GET", rota, nil), 403)
	expect(t, semPermissao.do("GET", "/v1/vendas/"+id+"/assinatura-presencial/foto", nil), 404) // orçamento não sai pela rota de vendas
	if pa := h.anon().do("GET", "/v1/publico/pedidos/"+c.do("GET", "/v1/orcamentos/"+id, nil).M()["token"].(string), nil); assinaturaDe(pa)["tem_foto"] != false {
		t.Fatalf("o link público não fala da foto: %v", assinaturaDe(pa))
	}

	// a venda gerada do mesmo pedido mostra a foto
	g := c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{})
	expect(t, g, 200)
	expect(t, c.do("GET", "/v1/vendas/"+id+"/assinatura-presencial/foto", nil), 200)

	// retenção: passados 12 meses sai só a foto
	outroID, r := assinar(map[string]any{"foto": jpegMini})
	expect(t, r, 200)
	h.sysExec(t, `UPDATE assinaturas SET created_at = now() - interval '13 months' WHERE pedido_id = $1`, id)
	reg := registroRetencao(t, h)
	if _, err := reg.Rodar(context.Background(), "assinaturas-foto"); err != nil {
		t.Fatal(err)
	}
	if h.sysInt(t, `SELECT count(*) FROM assinaturas WHERE pedido_id = $1 AND foto IS NULL AND imagem IS NOT NULL`, id) != 1 {
		t.Fatal("a foto vencida sai e a assinatura fica")
	}
	if h.sysInt(t, `SELECT count(*) FROM assinaturas WHERE pedido_id = $1 AND foto IS NOT NULL`, outroID) != 1 {
		t.Fatal("a foto recente fica")
	}

	// LGPD: o relatório do titular cita a foto e a anonimização a apaga (cliente sem conta em aberto)
	novo := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Titular da Fachada"})
	expect(t, novo, 201)
	cliente = novo.M()["id"].(string)
	doTitular, r := assinar(map[string]any{"foto": jpegMini})
	expect(t, r, 200)
	rel := c.do("POST", "/v1/clientes/"+cliente+"/privacidade/relatorio", map[string]any{"formato": "json", "solicitante": "no balcão"})
	expect(t, rel, 200)
	if !strings.Contains(string(rel.Body), "assinaturas.foto") {
		t.Fatalf("relatório sem a foto da fachada: %s", rel.Body)
	}
	cod := h.sysInt(t, `SELECT codigo FROM pessoas WHERE id = $1`, cliente)
	a := c.do("POST", "/v1/clientes/"+cliente+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(cod), "solicitante": "no balcão"})
	expect(t, a, 200)
	if h.sysInt(t, `SELECT count(*) FROM assinaturas WHERE pedido_id = $1 AND foto IS NULL AND imagem IS NOT NULL`, doTitular) != 1 {
		t.Fatalf("a anonimização tira a foto e deixa a assinatura: %s", a.Body)
	}
}
