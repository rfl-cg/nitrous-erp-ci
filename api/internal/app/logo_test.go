package app_test

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestLogoLoja(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Marca A")
	b, _ := h.empresa("Marca B")
	me := a.do("GET", "/v1/auth/me", nil).M()
	id := me["loja_atual"].(map[string]any)["id"].(string)
	path := "/v1/lojas/" + id + "/logo"
	expect(t, a.do("GET", path, nil), 200)
	x := montarVendas(t, a)
	pedido := a.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-12", "itens": []map[string]any{{"item_id": x.servico, "quantidade": "1"}}})
	expect(t, pedido, 201)
	impressao := "/v1/orcamentos/" + pedido.M()["id"].(string) + "/impressao"
	if v := a.do("GET", impressao, nil).M()["logo"]; v != "" {
		t.Fatalf("sem logo: %v", v)
	}
	var img bytes.Buffer
	_ = png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	expect(t, a.upload(path, "marca.png", img.Bytes()), 200)
	r := a.do("GET", path, nil)
	expect(t, r, 200)
	if !strings.HasPrefix(r.M()["imagem"].(string), "data:image/png;base64,") {
		t.Fatal("logo ausente")
	}
	if v := a.do("GET", impressao, nil).M()["logo"]; v != r.M()["imagem"] {
		t.Fatal("logo ausente na impressao")
	}
	expect(t, b.do("GET", path, nil), 404)
	expect(t, b.upload(path, "marca.png", img.Bytes()), 404)
	expect(t, b.do("DELETE", path, nil), 404)
	expect(t, a.upload(path, "ataque.svg", []byte(`<svg onload="alert(1)"/>`)), 422)
	expect(t, a.upload(path, "grande.png", make([]byte, (2<<20)+1)), 422)
	expect(t, a.do("DELETE", path, nil), 204)
	if got := a.do("GET", path, nil).M()["imagem"]; got != "" {
		t.Fatalf("removida: %v", got)
	}
}
