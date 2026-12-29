package app_test

import (
	"bytes"
	"testing"

	"github.com/google/uuid"
)

// CEL-09B: resposta perdida seguida de nova tentativa. A mesma Idempotency-Key devolve o resultado original, sem aplicar o
// reajuste outra vez nem criar outro cadastro; outro corpo é recusado; a chave de uma empresa não alcança a outra.

// repetida confere que a segunda resposta é a primeira, devolvida do registro.
func repetida(t *testing.T, primeira, segunda resp) {
	t.Helper()
	expect(t, primeira, 201)
	expect(t, segunda, 201)
	if !bytes.Equal(primeira.Body, segunda.Body) || segunda.Header.Get("Idempotent-Replayed") != "true" || primeira.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("a repetição não devolveu o original: %s | %s", primeira.Body, segunda.Body)
	}
}

// propria confere que a resposta é uma gravação nova da própria empresa, e não a guardada de outra.
func propria(t *testing.T, outra, minha resp) {
	t.Helper()
	expect(t, minha, 201)
	if minha.Header.Get("Idempotent-Replayed") != "" || minha.M()["id"] == outra.M()["id"] {
		t.Fatalf("a chave de outra empresa foi reaproveitada: %s", minha.Body)
	}
}

func TestIdempotenciaDoReajusteDePrecos(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Reajuste Repetido A")
	b, emailB := h.empresa("Reajuste Repetido B")
	ba, bb := carregarBase(t, a), carregarBase(t, b)
	itemA := criarProdutoReaj(t, a, ba, "Alfa", "8,00", "10,00")
	itemB := criarProdutoReaj(t, b, bb, "Alfa", "8,00", "10,00")
	corpo := func(item, valor string) map[string]any {
		return map[string]any{"filtro": map[string]any{"ids": []string{item}}, "regra": regraReaj("percentual", valor, []string{"preco"}, "nenhum"), "esperado_afetados": 1}
	}
	historico := func(email string) int {
		return contar(t, h, `SELECT count(*) FROM reajustes_preco WHERE tenant_id = $1`, tenantDe(t, h, email))
	}

	r1 := a.doChave("POST", "/v1/reajustes-preco", "reajuste-0001", corpo(itemA, "10"))
	repetida(t, r1, a.doChave("POST", "/v1/reajustes-preco", "reajuste-0001", corpo(itemA, "10")))
	if v := precoDoProduto(t, a, itemA); v != "11.00" || historico(emailA) != 1 {
		t.Fatalf("o percentual foi aplicado de novo: preço %s, %d reajustes", v, historico(emailA))
	}
	// mesma chave, outro conteúdo: recusado, sem tocar no preço
	expect(t, a.doChave("POST", "/v1/reajustes-preco", "reajuste-0001", corpo(itemA, "20")), 422)
	if v := precoDoProduto(t, a, itemA); v != "11.00" || historico(emailA) != 1 {
		t.Fatalf("o corpo recusado gravou: preço %s, %d reajustes", v, historico(emailA))
	}
	// a mesma chave em outra empresa é o reajuste dela
	propria(t, r1, b.doChave("POST", "/v1/reajustes-preco", "reajuste-0001", corpo(itemB, "10")))
	if precoDoProduto(t, b, itemB) != "11.00" || precoDoProduto(t, a, itemA) != "11.00" || historico(emailB) != 1 || historico(emailA) != 1 {
		t.Fatal("as empresas não ficaram isoladas")
	}
}

func TestIdempotenciaDosCadastrosDeItens(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Cadastro Repetido A")
	b, emailB := h.empresa("Cadastro Repetido B")
	ba, bb := carregarBase(t, a), carregarBase(t, b)
	itemA := criarProdutoReaj(t, a, ba, "Alvo", "8,00", "10,00")
	itemB := criarProdutoReaj(t, b, bb, "Alvo", "8,00", "10,00")

	casos := []struct {
		rota, tabela string
		corpo        func(x base, item, nome string) map[string]any
	}{
		// código em branco: sem a chave, a repetição criaria outro cadastro com outro código gerado
		{"/v1/produtos", "itens", func(x base, _, nome string) map[string]any { return produto(x, nome, nil) }},
		{"/v1/servicos", "itens", func(x base, _, nome string) map[string]any {
			return map[string]any{"nome": nome, "valor_venda": "50", "lojas": []map[string]any{{"loja_id": x.loja}}}
		}},
		{"/v1/promocoes", "promocoes", func(_ base, item, nome string) map[string]any {
			return map[string]any{"nome": nome, "tipo": "percentual", "escopo": "item", "valor": "10", "alvos": []map[string]any{{"item_id": item}}}
		}},
		{"/v1/cupons", "cupons", func(_ base, _, nome string) map[string]any {
			return map[string]any{"codigo": nome, "tipo": "percentual", "valor": "10"}
		}},
	}
	for _, caso := range casos {
		t.Run(caso.rota, func(t *testing.T) {
			linhas := func(tenant uuid.UUID) int {
				return contar(t, h, `SELECT count(*) FROM `+caso.tabela+` WHERE tenant_id = $1`, tenant)
			}
			ta, tb := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
			antesA, antesB := linhas(ta), linhas(tb)
			chave := "cadastro-" + caso.rota[4:]

			r1 := a.doChave("POST", caso.rota, chave, caso.corpo(ba, itemA, "PRIMEIRO"))
			repetida(t, r1, a.doChave("POST", caso.rota, chave, caso.corpo(ba, itemA, "PRIMEIRO")))
			if n := linhas(ta) - antesA; n != 1 {
				t.Fatalf("a repetição criou outro registro: %d", n)
			}
			expect(t, a.doChave("POST", caso.rota, chave, caso.corpo(ba, itemA, "SEGUNDO")), 422)
			if n := linhas(ta) - antesA; n != 1 {
				t.Fatalf("o corpo recusado gravou: %d", n)
			}
			propria(t, r1, b.doChave("POST", caso.rota, chave, caso.corpo(bb, itemB, "PRIMEIRO")))
			if linhas(ta)-antesA != 1 || linhas(tb)-antesB != 1 {
				t.Fatal("as empresas não ficaram isoladas")
			}
		})
	}
}
