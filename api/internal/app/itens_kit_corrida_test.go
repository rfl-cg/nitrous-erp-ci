package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// ITM-24: salvar o kit com a variação P e excluir P ao mesmo tempo. A exclusão trava (FOR UPDATE) as linhas que vai apagar
// antes do kitVivo, e o salvar do kit trava os componentes (FOR SHARE) logo antes de gravar a composição; quem chega
// depois espera a trava do outro e, quando ele confirma, recusa com a mensagem de hoje.
func TestKitEExclusaoDaVariacaoEmCorrida(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Kit Corrida")
	b := carregarBase(t, c)
	tenant := tenantDe(t, h, email)

	r := c.do("POST", "/v1/produtos", produto(b, "Meia", nil))
	expect(t, r, 201)
	avulso := r.M()["id"].(string)

	// grade monta um pai com P e M e um kit que ainda não tem P
	type grade struct{ pai, varP, varM, kit, codigo string }
	n := 0
	montar := func() grade {
		t.Helper()
		n++
		sufixo := string(rune('A' + n))
		r := c.do("POST", "/v1/produtos", produto(b, "Camiseta "+sufixo, map[string]any{"possui_variacoes": true,
			"variacoes": []map[string]any{{"variacao": "P"}, {"variacao": "M"}}}))
		expect(t, r, 201)
		pai := r.M()
		vs := pai["variacoes"].([]any)
		g := grade{pai: pai["id"].(string), varP: vs[0].(map[string]any)["id"].(string), varM: vs[1].(map[string]any)["id"].(string), codigo: pai["codigo"].(string)}
		r = c.do("POST", "/v1/produtos", produto(b, "Kit "+sufixo, map[string]any{"possui_composicao": true,
			"componentes": []map[string]any{{"item_id": avulso, "quantidade": "1"}}}))
		expect(t, r, 201)
		g.kit = r.M()["id"].(string)
		return g
	}
	// o kit que está sendo salvo com P: trava P como o salvar do kit (FOR SHARE) e grava a composição, sem confirmar
	const kitComP = `WITH p AS (SELECT id FROM itens WHERE id = $3 AND deleted_at IS NULL FOR SHARE)
		INSERT INTO item_componentes (tenant_id, item_id, componente_id, quantidade) SELECT $1, $2, id, 1 FROM p`
	const esperaExclusao = "ORDER BY id FOR UPDATE"
	const kitVivo = "Este item faz parte de um kit. Remova-o da composição antes de excluir."

	// kit primeiro: cada exclusão espera o kit confirmar e recusa com 409
	t.Run("kit primeiro, excluir", func(t *testing.T) {
		g := montar()
		r := corridaDeTrava(t, h, "a trava do kit", esperaExclusao, kitComP, []any{tenant, g.kit, g.varP}, func() resp {
			return c.do("DELETE", "/v1/produtos/"+g.pai, nil)
		})
		exigirConflito(t, r, kitVivo)
		expect(t, c.do("GET", "/v1/produtos/"+g.pai, nil), 200)
	})
	t.Run("kit primeiro, exclusao em massa", func(t *testing.T) {
		g := montar()
		r := corridaDeTrava(t, h, "a trava do kit", esperaExclusao, kitComP, []any{tenant, g.kit, g.varP}, func() resp {
			return c.do("POST", "/v1/produtos/acoes-em-massa", map[string]any{"ids": []string{g.pai}, "acao": "excluir"})
		})
		exigirConflito(t, r, "Algum dos itens faz parte de um kit. Remova-o da composição antes de excluir.")
		expect(t, c.do("GET", "/v1/produtos/"+g.pai, nil), 200)
	})
	t.Run("kit primeiro, edicao que tira P", func(t *testing.T) {
		g := montar()
		r := corridaDeTrava(t, h, "a trava do kit", esperaExclusao, kitComP, []any{tenant, g.kit, g.varP}, func() resp {
			return c.do("PUT", "/v1/produtos/"+g.pai, produto(b, "Camiseta", map[string]any{"codigo": g.codigo, "possui_variacoes": true,
				"variacoes": []map[string]any{{"id": g.varM, "variacao": "M"}}}))
		})
		expect(t, r, 409)
		if !strings.Contains(string(r.Body), "A variação P é componente do kit Kit ") {
			t.Fatalf("mensagem: %s", r.Body)
		}
		r = c.do("GET", "/v1/produtos/"+g.pai, nil)
		expect(t, r, 200)
		if len(r.M()["variacoes"].([]any)) != 2 {
			t.Fatalf("a variação saiu: %s", r.Body)
		}
	})

	// exclusão primeiro: o salvar do kit espera a exclusão confirmar e recusa P com o 422 de componentes
	excluirP := map[string]struct {
		sql string
		pai bool // $1 é o pai (a exclusão leva as variações); senão, é a própria P
	}{
		"excluir":           {`UPDATE itens SET deleted_at = now(), ativo = false WHERE (id = $1 OR pai_id = $1) AND deleted_at IS NULL`, true},
		"edicao que tira P": {`UPDATE itens SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, false},
	}
	for nome, ex := range excluirP {
		t.Run("exclusao primeiro, "+nome, func(t *testing.T) {
			g := montar()
			alvo := g.varP
			if ex.pai {
				alvo = g.pai
			}
			r := corridaDeTrava(t, h, "a trava da exclusão", "FOR SHARE", ex.sql, []any{alvo}, func() resp {
				return c.do("POST", "/v1/produtos", produto(b, "Kit novo "+nome, map[string]any{"possui_composicao": true,
					"componentes": []map[string]any{{"item_id": g.varP, "quantidade": "2"}}}))
			})
			expect(t, r, 422)
			if m := campoErro(r, "componentes"); m != "Algum item selecionado não existe ou foi excluído." {
				t.Fatalf("componentes: %q (%s)", m, r.Body)
			}
			var vivos int
			if err := h.db.Sys.QueryRow(t.Context(), `SELECT count(*) FROM item_componentes c JOIN itens k ON k.id = c.item_id
				WHERE c.componente_id = $1 AND k.deleted_at IS NULL`, uuid.MustParse(g.varP)).Scan(&vivos); err != nil || vivos != 0 {
				t.Fatalf("kit vivo com P excluída: %d (%v)", vivos, err)
			}
		})
	}
}
