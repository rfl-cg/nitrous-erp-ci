package app_test

import (
	"testing"
)

// CEL-09B: cada variação pode ter a própria foto; sem ela, vale a do produto.

type variacaoFoto struct {
	id, foto string
	proprias []string
}

func variacoesDoProduto(t *testing.T, c *client, produtoID string) map[string]variacaoFoto {
	t.Helper()
	r := c.do("GET", "/v1/produtos/"+produtoID, nil)
	expect(t, r, 200)
	saida := map[string]variacaoFoto{}
	for _, bruta := range r.M()["variacoes"].([]any) {
		v := bruta.(map[string]any)
		linha := variacaoFoto{id: v["id"].(string)}
		linha.foto, _ = v["foto_id"].(string)
		proprias, _ := v["fotos_proprias"].([]any)
		for _, f := range proprias {
			linha.proprias = append(linha.proprias, f.(map[string]any)["id"].(string))
		}
		saida[v["variacao"].(string)] = linha
	}
	return saida
}

func TestFotoDaVariacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Foto Variacao")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Camiseta", map[string]any{"possui_variacoes": true,
		"variacoes": []map[string]any{
			{"variacao": "P", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "3"}}},
			{"variacao": "M", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "4"}}},
		}}))
	expect(t, r, 201)
	pai := r.M()["id"].(string)
	enviar := func(quem *client, id string) resp {
		return quem.upload("/v1/produtos/"+id+"/fotos", "foto.png", fotoPNG(t, 200, 150))
	}

	r = enviar(c, pai)
	expect(t, r, 201)
	doProduto := r.M()["id"].(string)
	vs := variacoesDoProduto(t, c, pai)
	p, m := vs["P"].id, vs["M"].id
	if vs["P"].foto != doProduto || len(vs["P"].proprias) != 0 {
		t.Fatalf("sem foto própria, a variação mostra a do produto: %+v", vs["P"])
	}

	r = enviar(c, p)
	expect(t, r, 201)
	primeira := r.M()["id"].(string)
	vs = variacoesDoProduto(t, c, pai)
	if vs["P"].foto != primeira || len(vs["P"].proprias) != 1 || vs["P"].proprias[0] != primeira {
		t.Fatalf("foto própria: %+v", vs["P"])
	}
	if vs["M"].foto != doProduto || len(vs["M"].proprias) != 0 {
		t.Fatalf("a foto de uma variação não passa para a outra: %+v", vs["M"])
	}
	if fotos := c.do("GET", "/v1/produtos/"+pai, nil).M()["fotos"].([]any); len(fotos) != 1 {
		t.Fatalf("a foto da variação não entra nas fotos do produto: %v", fotos)
	}

	// ordem: a primeira é a principal da variação
	r = enviar(c, p)
	expect(t, r, 201)
	segunda := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/produtos/"+p+"/fotos/ordem", map[string]any{"ids": []string{segunda, primeira}}), 200)
	if v := variacoesDoProduto(t, c, pai)["P"]; v.foto != segunda {
		t.Fatalf("ordem das fotos da variação: %+v", v)
	}

	// permissão: quem só consulta o produto não envia, não ordena e não exclui
	leitor := usuarioCom(t, h, c, "So consulta", "consulta.foto@nitrous.test", []string{"itens.produtos.ver"})
	expect(t, enviar(leitor, p), 403)
	expect(t, leitor.do("PUT", "/v1/produtos/"+p+"/fotos/ordem", map[string]any{"ids": []string{primeira, segunda}}), 403)
	expect(t, leitor.do("DELETE", "/v1/anexos/"+segunda, nil), 403)

	// isolamento: outra empresa não alcança a variação nem a foto dela
	outra, _ := h.empresa("Foto Variacao Outra")
	expect(t, enviar(outra, p), 404)
	expect(t, outra.do("PUT", "/v1/produtos/"+p+"/fotos/ordem", map[string]any{"ids": []string{primeira, segunda}}), 404)
	expect(t, outra.do("DELETE", "/v1/anexos/"+segunda, nil), 404)

	// a rota de serviços não alcança a variação de um produto
	expect(t, c.upload("/v1/servicos/"+p+"/fotos", "foto.png", fotoPNG(t, 200, 150)), 404)

	// MCP: a ordem usa o mesmo serviço do HTTP
	ag, _ := novoAgente(t, h, c, "Fotos", "mcp:read", "mcp:write")
	if res := ag.chama("ordenar_fotos_item", map[string]any{"tipo": "produto", "id": p, "ids": []string{primeira, segunda}}); res.IsError {
		t.Fatalf("ordenar_fotos_item na variação: %s", textoMCP(res))
	}
	if v := variacoesDoProduto(t, c, pai)["P"]; v.foto != primeira {
		t.Fatalf("ordem pelo MCP: %+v", v)
	}

	// sem foto própria, volta a do produto
	expect(t, c.do("DELETE", "/v1/anexos/"+primeira, nil), 204)
	expect(t, c.do("DELETE", "/v1/anexos/"+segunda, nil), 204)
	if v := variacoesDoProduto(t, c, pai)["P"]; v.foto != doProduto || len(v.proprias) != 0 {
		t.Fatalf("volta para a foto do produto: %+v", v)
	}

	// produto excluído: a variação deixa de receber foto
	expect(t, c.do("DELETE", "/v1/produtos/"+pai, nil), 204)
	expect(t, enviar(c, m), 404)
}
