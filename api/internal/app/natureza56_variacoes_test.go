package app_test

import (
	"context"
	"testing"
)

// comVariacoes cria um produto com as variações P e M e depois mexe na linha do pai, como uma venda ou um saldo de variação fazem.
// O pai passa a vir depois das variações na tabela: um UPDATE só com os dois caía no 27000 do Postgres, porque o gatilho
// app_itens_catalogo da variação atualiza o pai.
func comVariacoes(t *testing.T, h *harness, c *client, b base, nome string, extra map[string]any) string {
	t.Helper()
	p := map[string]any{"ncm": "10063021", "origem": 0, "valor_venda": "20.00", "possui_variacoes": true,
		"variacoes": []map[string]any{{"variacao": "P"}, {"variacao": "M"}}}
	for k, v := range extra {
		p[k] = v
	}
	r := c.do("POST", "/v1/produtos", produto(b, nome, p))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET catalogo_atualizado_em = clock_timestamp() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

// natureza-56: renomear a natureza citada num produto com variações (as variações copiam as regras do pai).
func TestNatureza56RenomearComVariacoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Natureza Variações")
	x := montarFiscal(t, c)
	corpo := func(nome string) map[string]any {
		return map[string]any{"nome": nome, "tipo": "saida", "finalidade": 1, "consumidor_final": false, "atendimento": 0,
			"grupo_id": x.grupo["Venda de mercadoria"], "cfop_interno": "5910", "cfop_interestadual": "6910", "lojas": []string{x.b.loja}}
	}
	criar := func(nome string) map[string]any {
		t.Helper()
		r := c.do("POST", "/v1/fiscal/naturezas", corpo(nome))
		expect(t, r, 201)
		return r.M()
	}
	renomear := func(n map[string]any, nome string) resp {
		t.Helper()
		var atual map[string]any
		c.do("GET", "/v1/fiscal/naturezas/"+n["id"].(string), nil).JSON(&atual)
		b := corpo(nome)
		b["versao"] = atual["atualizado_em"]
		return c.do("PUT", "/v1/fiscal/naturezas/"+n["id"].(string), b)
	}
	regras := func(natureza string) []map[string]any {
		return []map[string]any{{"grupo_tributacao": "Venda de mercadoria", "cfop_interno": "5403", "natureza": natureza}}
	}
	citando := func(pai, natureza string) int {
		t.Helper()
		return contar8(t, h, `SELECT count(*) FROM itens WHERE (id = $1 OR pai_id = $1) AND regras_fiscais->0->>'natureza' = $2`, pai, natureza)
	}

	nat := criar("Bonificação")
	pai := comVariacoes(t, h, c, x.b, "Camiseta bonificada", map[string]any{"regras_fiscais": regras("Bonificação")})
	if got := citando(pai, "Bonificação"); got != 3 {
		t.Fatalf("as variações deveriam copiar a regra: %d", got)
	}
	// Variação não conta como produto nem como outra regra.
	var uso map[string]any
	c.do("GET", "/v1/fiscal/naturezas/"+nat["id"].(string), nil).JSON(&uso)
	if uso["em_regras"] != float64(1) || uso["em_itens"] != float64(1) {
		t.Fatalf("contagem com variações: %v", uso)
	}
	r := renomear(nat, "Brinde")
	expect(t, r, 200)
	if got := citando(pai, "Brinde"); got != 3 || r.M()["em_regras"] != float64(1) {
		t.Fatalf("pai e variações deveriam seguir o nome: %d %s", got, r.Body)
	}
	if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id=$1 AND dados->>'regras_fiscais_atualizadas'='1'`, nat["id"]); n != 1 {
		t.Fatalf("auditoria: %d", n)
	}

	// Produto excluído não conta nem segura a renomeação, mas a regra dele vai junto: se voltar, não cita um nome que sumiu.
	velha := criar("Velha")
	excluido := comVariacoes(t, h, c, x.b, "Camiseta excluída", map[string]any{"regras_fiscais": regras("Velha")})
	expect(t, c.do("DELETE", "/v1/produtos/"+excluido, nil), 204)
	criar("Amostra")
	var semUso map[string]any
	c.do("GET", "/v1/fiscal/naturezas/"+velha["id"].(string), nil).JSON(&semUso)
	if semUso["em_regras"] != float64(0) || semUso["em_itens"] != float64(0) {
		t.Fatalf("excluído não conta: %v", semUso)
	}
	expect(t, renomear(velha, "amostra"), 200)
	if got := citando(excluido, "amostra"); got != 3 {
		t.Fatalf("o excluído deveria seguir o nome: %d", got)
	}
}

// As ações em massa e a exclusão alcançam produto e variações no mesmo pedido.
func TestItensComVariacoesEmMassaEExclusao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Massa Variações")
	x := montarFiscal(t, c)
	r := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Roupas"})
	expect(t, r, 201)
	grupo := r.M()["id"].(string)

	quantos := func(pai, condicao string) int {
		t.Helper()
		return contar8(t, h, `SELECT count(*) FROM itens WHERE (id = $1 OR pai_id = $1) AND `+condicao, pai)
	}
	for _, caso := range []struct {
		nome     string
		corpo    map[string]any
		condicao string
	}{
		{"inativar", map[string]any{"acao": "inativar"}, "NOT ativo"},
		{"ativar", map[string]any{"acao": "ativar"}, "ativo"},
		{"trocar_grupo", map[string]any{"acao": "trocar_grupo", "grupo_id": grupo}, "grupo_id IS NOT NULL"},
		{"ajustar", map[string]any{"acao": "ajustar", "ncm": "22021000"}, "ncm = '22021000'"},
		{"excluir", map[string]any{"acao": "excluir"}, "deleted_at IS NOT NULL"},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			pai := comVariacoes(t, h, c, x.b, "Camiseta "+caso.nome, nil)
			caso.corpo["ids"] = []string{pai}
			expect(t, c.do("POST", "/v1/produtos/acoes-em-massa", caso.corpo), 200)
			if got := quantos(pai, caso.condicao); got != 3 {
				t.Fatalf("pai e variações: %d", got)
			}
		})
	}
	t.Run("excluir um", func(t *testing.T) {
		pai := comVariacoes(t, h, c, x.b, "Camiseta avulsa", nil)
		expect(t, c.do("DELETE", "/v1/produtos/"+pai, nil), 204)
		if got := quantos(pai, "deleted_at IS NOT NULL"); got != 3 {
			t.Fatalf("pai e variações: %d", got)
		}
	})
}

// Excluir o grupo solta o produto dele. A chave estrangeira (ON DELETE SET NULL) faria isso num UPDATE só em produto e
// variações, que cai no 27000.
func TestExcluirGrupoDeProdutoComVariacoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Grupo Variações")
	x := montarFiscal(t, c)
	r := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Roupas"})
	expect(t, r, 201)
	grupo := r.M()["id"].(string)

	pai := comVariacoes(t, h, c, x.b, "Camiseta agrupada", map[string]any{"grupo_id": grupo})
	agrupados := func() int {
		t.Helper()
		return contar8(t, h, `SELECT count(*) FROM itens WHERE (id = $1 OR pai_id = $1) AND grupo_id IS NOT NULL`, pai)
	}
	if got := agrupados(); got != 3 {
		t.Fatalf("as variações deveriam estar no grupo: %d", got)
	}
	expect(t, c.do("DELETE", "/v1/grupos-produtos/"+grupo, nil), 204)
	if got := agrupados(); got != 0 {
		t.Fatalf("o grupo deveria sair do produto e das variações: %d", got)
	}
}
