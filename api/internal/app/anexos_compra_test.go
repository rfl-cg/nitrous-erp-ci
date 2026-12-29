package app_test

import (
	"bytes"
	"testing"
)

// ANX-02: anexos da compra (nota do fornecedor, boleto, comprovante) pela API genérica /v1/anexos.
func TestAnexosDaCompra(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Anexo Compra")
	c := x.c
	id := x.comprar(t, x.emAberto)
	q := "?entidade=compra&entidade_id=" + id

	// enviar, listar, baixar
	r := c.upload("/v1/anexos"+q, "nota.txt", []byte("nota do fornecedor"))
	expect(t, r, 201)
	aid := r.M()["id"].(string)
	var lista []map[string]any
	r = c.do("GET", "/v1/anexos"+q, nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista) != 1 || lista[0]["nome"] != "nota.txt" {
		t.Fatalf("anexos da compra: %v", lista)
	}
	r = c.do("GET", "/v1/anexos/"+aid, nil)
	expect(t, r, 200)
	if string(r.Body) != "nota do fornecedor" {
		t.Fatalf("download: %s", r.Body)
	}
	// o tipo vem do conteúdo, como nos outros anexos
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	r = c.upload("/v1/anexos"+q, "comprovante.png", png)
	expect(t, r, 201)
	if r.M()["mime"] != "image/png" {
		t.Fatalf("mime: %v", r.M()["mime"])
	}

	// limites: vazio e acima de 5 MB
	expect(t, c.upload("/v1/anexos"+q, "vazio.txt", nil), 422)
	expect(t, c.upload("/v1/anexos"+q, "grande.bin", bytes.Repeat([]byte("a"), 5<<20+1)), 422)

	// outra empresa: não enxerga a compra, nem baixa o arquivo
	b, _ := h.empresa("Outra Anexo Compra")
	expect(t, b.do("GET", "/v1/anexos"+q, nil), 404)
	expect(t, b.upload("/v1/anexos"+q, "x.txt", []byte("x")), 404)
	expect(t, b.do("GET", "/v1/anexos/"+aid, nil), 404)
	expect(t, b.do("DELETE", "/v1/anexos/"+aid, nil), 404)

	// sem permissão: quem só vê a compra lista e baixa, mas não envia nem apaga; sem ver nada, nem lista
	loja := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	usuario := func(nome, email string, perms []string, lojaDele any) *client {
		g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": nome, "permissoes": perms})
		expect(t, g, 201)
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []any{lojaDele}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "anexo-compra-123"}}), 201)
		l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "anexo-compra-123"})
		expect(t, l, 200)
		return &client{h: h, token: l.M()["access_token"].(string)}
	}
	leitor := usuario("Leitor compras", "leitor.anexo@nitrous.test", []string{"estoque.compras.ver"}, loja)
	expect(t, leitor.do("GET", "/v1/anexos"+q, nil), 200)
	expect(t, leitor.do("GET", "/v1/anexos/"+aid, nil), 200)
	expect(t, leitor.upload("/v1/anexos"+q, "y.txt", []byte("y")), 403)
	expect(t, leitor.do("DELETE", "/v1/anexos/"+aid, nil), 403)
	cego := usuario("Sem compras", "cego.anexo@nitrous.test", []string{"itens.produtos.ver"}, loja)
	expect(t, cego.do("GET", "/v1/anexos"+q, nil), 403)
	expect(t, cego.do("GET", "/v1/anexos/"+aid, nil), 403)

	// só com acesso a outra loja: a compra é de uma loja que ele não alcança
	filial := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Anexo"})
	expect(t, filial, 201)
	outraLoja := usuario("Outra loja", "outra.loja.anexo@nitrous.test", []string{"estoque.compras.ver", "estoque.compras.editar"}, filial.M()["id"])
	expect(t, outraLoja.do("GET", "/v1/anexos"+q, nil), 403)
	expect(t, outraLoja.upload("/v1/anexos"+q, "w.txt", []byte("w")), 403)
	expect(t, outraLoja.do("GET", "/v1/anexos/"+aid, nil), 403)
	expect(t, outraLoja.do("DELETE", "/v1/anexos/"+aid, nil), 403)

	// apagar
	expect(t, c.do("DELETE", "/v1/anexos/"+aid, nil), 204)
	expect(t, c.do("GET", "/v1/anexos/"+aid, nil), 404)

	// compra apagada (deleted_at): nada de listar nem enviar
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{id}}), 200)
	expect(t, c.do("GET", "/v1/anexos"+q, nil), 404)
	expect(t, c.upload("/v1/anexos"+q, "z.txt", []byte("z")), 404)
}
