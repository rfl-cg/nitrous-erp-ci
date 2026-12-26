package app_test

import (
	"context"
	"testing"
)

// Sonda da re-revisão loja-formulario-63. Falha de propósito para imprimir o que o servidor responde. Não vai para o branch.
func TestRev63Sonda(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Sonda Rev63")
	produtoID, _ := prepararFrete(t, h, c, email)
	matriz := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO fiscal_lojas (tenant_id, loja_id, cep) SELECT tenant_id, id, '01310-100' FROM lojas WHERE id = $1 ON CONFLICT (loja_id) DO UPDATE SET cep = EXCLUDED.cep`, filial); err != nil {
		t.Log("fiscal_lojas:", err)
	}
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, l, 200)
	r = h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": l.M()["refresh_token"], "loja_id": filial})
	expect(t, r, 200)
	naFilial := &client{h: h, token: r.M()["access_token"].(string)}

	for loja, valor := range map[string]string{matriz: "10", filial: "99"} {
		regraFrete(t, c, map[string]any{"nome": "Faixa " + valor, "tipo": "cep", "cep_de": "44000-000", "cep_ate": "44999-999", "valor": valor, "loja_id": loja})
	}
	// tela da matriz, sessão já na filial: a cotação passa e de quem é o preço?
	r = naTela(naFilial, matriz, "POST", "/v1/vendas/frete/cotar", map[string]any{"cep_destino": "44001-000", "pacote": map[string]any{"peso_kg": "1", "largura_cm": "10", "altura_cm": "10", "comprimento_cm": "10"}})
	t.Errorf("SONDA frete (tela=matriz, sessao=filial): %d %s", r.Status, r.Body)

	// tabela de preço só da matriz, gravada com a sessão e a tela na filial («Gravar na filial»)
	r = c.do("POST", "/v1/tabelas-preco", map[string]any{"nome": "So matriz", "lucro_pct": "10", "lojas": []string{matriz}})
	expect(t, r, 201)
	tabela := r.M()["id"].(string)
	r = c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da Sonda"})
	expect(t, r, 201)
	cliente := r.M()["id"].(string)
	r = c.do("POST", "/v1/servicos", map[string]any{"nome": "Servico da sonda", "custo": "1", "valor_venda": "100", "lojas": []map[string]any{{"loja_id": matriz}, {"loja_id": filial}}})
	expect(t, r, 201)
	servico := r.M()["id"].(string)
	r = naTela(naFilial, filial, "POST", "/v1/orcamentos", map[string]any{"cliente_id": cliente, "data": "2026-03-10",
		"itens": []map[string]any{{"item_id": servico, "quantidade": "1", "tabela_id": tabela, "valor_unit": "77"}}})
	t.Errorf("SONDA tabela da matriz gravada na filial: %d %.900s", r.Status, r.Body)
	_ = produtoID
}
