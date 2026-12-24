package app_test

import (
	"context"
	"testing"
)

// FID-03: na mesclagem de cadastros os pontos acompanham o que fica; devolução, cancelamento e vale cancelado de antes da mesclagem
// passam a valer para ele. O livro continua só de inclusão.

func clienteNovoPontos(t *testing.T, c *client, nome string) string {
	t.Helper()
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": nome, "razao_social": nome + " Ltda"})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func somaLivro(t *testing.T, h *harness, cliente string) (n int) {
	t.Helper()
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(sum(pontos), 0) FROM fidelidade_movimentos WHERE cliente_id = $1`, cliente).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func mesclarClientes(t *testing.T, c *client, destino, origem string) {
	t.Helper()
	expect(t, c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": destino, "origem_id": origem}), 200)
}

func TestFidelidadeMesclagemLevaOsPontosEOsEstornos(t *testing.T) {
	h := setup(t)
	preparaTempo(t, h)
	c, _ := h.empresa("Loja Fidelidade Mescla")
	outra, _ := h.empresa("Loja Fidelidade Vizinha")
	x := montarVendas(t, c)
	ligarFidelidade(t, c, x.b.loja, nil)
	origem, destino := x.cliente, clienteNovoPontos(t, c, "Cliente Que Fica")

	v1 := vendaPontos(t, c, x, "2", nil)  // 31
	v2 := vendaPontos(t, c, x, "10", nil) // 156
	res := c.do("POST", "/v1/clientes/"+origem+"/fidelidade/resgatar", map[string]any{"loja_id": x.b.loja, "pontos": 100})
	expect(t, res, 201)
	vendaPontos(t, c, x, "1", map[string]any{"cliente_id": destino}) // 15
	if saldoPontos(t, c, origem) != 87 || saldoPontos(t, c, destino) != 15 {
		t.Fatal("antes da mesclagem")
	}

	mesclarClientes(t, c, destino, origem)
	if o, d := somaLivro(t, h, origem), saldoPontos(t, c, destino); o != 0 || d != 102 {
		t.Fatalf("depois da mesclagem: absorvido %d, fica %d", o, d)
	}
	// outra empresa não vê o extrato
	expect(t, outra.do("GET", "/v1/clientes/"+destino+"/fidelidade", nil), 404)

	// devolver metade da venda que mudou de cadastro tira de quem ficou
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v2["id"], "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "5"}}}), 201)
	if o, d := somaLivro(t, h, origem), saldoPontos(t, c, destino); o != 0 || d != 24 {
		t.Fatalf("devolução da venda movida: absorvido %d, fica %d", o, d)
	}
	// o vale de resgate feito antes da mesclagem, cancelado depois, devolve os pontos a quem ficou
	vr := c.do("GET", "/v1/vales-compra/codigo/"+res.M()["vale_codigo"].(string), nil)
	expect(t, vr, 200)
	expect(t, c.do("POST", "/v1/vales-compra/"+vr.M()["id"].(string)+"/cancelar", nil), 200)
	if o, d := somaLivro(t, h, origem), saldoPontos(t, c, destino); o != 0 || d != 124 {
		t.Fatalf("vale cancelado: absorvido %d, fica %d", o, d)
	}
	// cancelar a venda 1 também
	expect(t, c.do("PUT", "/v1/vendas/"+v1["id"].(string)+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	if o, d := somaLivro(t, h, origem), saldoPontos(t, c, destino); o != 0 || d != 93 {
		t.Fatalf("cancelamento da venda movida: absorvido %d, fica %d", o, d)
	}
	conferirLivro(t, h, c, destino)

	// os lotes levam a validade: tudo vence junto, só no cadastro que ficou
	rodaTempo(t, h, relogioFixo(t).AddDate(0, 12, 12))
	if o, d := somaLivro(t, h, origem), saldoPontos(t, c, destino); o != 0 || d != 0 {
		t.Fatalf("expiração depois da mesclagem: absorvido %d, fica %d", o, d)
	}
}

func TestFidelidadeMesclagemLevaADividaEmCorrente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Fidelidade Divida")
	x := montarVendas(t, c)
	ligarFidelidade(t, c, x.b.loja, nil)
	a, b, d := x.cliente, clienteNovoPontos(t, c, "Segundo Cadastro"), clienteNovoPontos(t, c, "Terceiro Cadastro")

	v := vendaPontos(t, c, x, "10", nil) // 156
	expect(t, c.do("POST", "/v1/clientes/"+a+"/fidelidade/resgatar", map[string]any{"loja_id": x.b.loja, "pontos": 100}), 201)
	mesclarClientes(t, c, b, a) // 56 em b
	mesclarClientes(t, c, d, b) // e de b para d
	if somaLivro(t, h, a) != 0 || somaLivro(t, h, b) != 0 || saldoPontos(t, c, d) != 56 {
		t.Fatal("corrente de mesclagens")
	}
	// devolução total depois das duas mesclagens: a dívida cai no último
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v["id"], "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "10"}}}), 201)
	if somaLivro(t, h, a) != 0 || somaLivro(t, h, b) != 0 || saldoPontos(t, c, d) != -100 {
		t.Fatalf("dívida: %d %d %d", somaLivro(t, h, a), somaLivro(t, h, b), saldoPontos(t, c, d))
	}
	// e a dívida já existente também muda de cadastro; o ganho seguinte a paga primeiro (nada a gastar)
	e := clienteNovoPontos(t, c, "Quarto Cadastro")
	mesclarClientes(t, c, e, d)
	vendaPontos(t, c, x, "2", map[string]any{"cliente_id": e}) // +31
	if somaLivro(t, h, d) != 0 || saldoPontos(t, c, e) != -69 {
		t.Fatalf("dívida transferida: %d %d", somaLivro(t, h, d), saldoPontos(t, c, e))
	}
}
