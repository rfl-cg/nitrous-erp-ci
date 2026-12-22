package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
)

// TAG-01: tags do produto, com o motor das etiquetas de cliente (platform/tags). Cadastro, vínculo, filtro nas listas e nos
// relatórios (a variação herda a tag do pai), isolamento entre empresas e a condição do público de marketing.

func TestTagsProdutoCadastroEFiltros(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Tags Produto")
	outra, _ := h.empresa("Tags Produto Vizinha")
	v := montarVendas(t, c)
	b := v.b

	// criar, renomear, nome repetido sem diferenciar caixa
	r := c.do("POST", "/v1/produtos/tags", map[string]any{"nome": "Promoção", "cor": "#ff0000"})
	expect(t, r, 201)
	promo := r.M()["id"].(string)
	if r.M()["cor"] != "#ff0000" {
		t.Fatalf("cor: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/produtos/tags", map[string]any{"nome": "PROMOÇÃO"}), 409)
	expect(t, c.do("POST", "/v1/produtos/tags", map[string]any{"nome": "Importado", "cor": "vermelho"}), 422)
	r = c.do("POST", "/v1/produtos/tags", map[string]any{"nome": "Importado"})
	expect(t, r, 201)
	imp := r.M()["id"].(string)
	r = c.do("PUT", "/v1/produtos/tags/"+promo, map[string]any{"nome": "Promoção de verão"})
	expect(t, r, 200)
	if r.M()["cor"] != "#ff0000" {
		t.Fatalf("renomear sem cor deve manter a cor: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/produtos/tags/"+imp, map[string]any{"nome": "Importados", "cor": ""}), 200)
	expect(t, c.do("PUT", "/v1/produtos/tags/"+uuid.NewString(), map[string]any{"nome": "Nada"}), 404)
	r = c.do("GET", "/v1/produtos/tags?q=import", nil)
	expect(t, r, 200)
	if r.M()["total"] != float64(1) {
		t.Fatalf("busca de tags: %s", r.Body)
	}

	// produto com variações herda a tag do pai
	r = c.do("POST", "/v1/produtos", produto(b, "Sabonete Tag", map[string]any{"possui_variacoes": true,
		"variacoes": []map[string]any{{"variacao": "Coco"}, {"variacao": "Limão"}}}))
	expect(t, r, 201)
	pai := r.M()["id"].(string)
	filho := r.M()["variacoes"].([]any)[0].(map[string]any)["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Caneta Tag", nil))
	expect(t, r, 201)
	caneta := r.M()["id"].(string)

	expect(t, c.do("PUT", "/v1/produtos/"+pai+"/tags", map[string]any{"tags": []string{promo, imp}}), 200)
	expect(t, c.do("PUT", "/v1/produtos/"+pai+"/tags", map[string]any{"tags": []string{uuid.NewString()}}), 404)
	// outra empresa não enxerga produto nem tag desta
	expect(t, outra.do("PUT", "/v1/produtos/"+pai+"/tags", map[string]any{"tags": []string{}}), 404)
	if r = outra.do("GET", "/v1/produtos/tags", nil); r.M()["total"] != float64(0) {
		t.Fatalf("tags de outra empresa: %s", r.Body)
	}
	r = c.do("GET", "/v1/produtos/"+filho+"/tags", nil)
	expect(t, r, 200)
	if tamanho(r) != 2 {
		t.Fatalf("variação deve mostrar as tags do pai: %s", r.Body)
	}
	// vincular em lote
	r = c.do("POST", "/v1/produtos/tags/em-massa", map[string]any{"ids": []string{caneta}, "adicionar": []string{promo}})
	expect(t, r, 200)
	expect(t, c.do("POST", "/v1/produtos/tags/em-massa", map[string]any{"ids": []string{caneta, uuid.NewString()}, "adicionar": []string{promo}}), 404)
	expect(t, c.do("POST", "/v1/produtos/tags/em-massa", map[string]any{"ids": []string{caneta}}), 422)

	// filtro na lista de produtos
	nomes := func(path string) string {
		r := c.do("GET", path, nil)
		expect(t, r, 200)
		var out []string
		for _, it := range r.M()["items"].([]any) {
			out = append(out, it.(map[string]any)["nome"].(string))
		}
		return strings.Join(out, ",")
	}
	if got := nomes("/v1/produtos?tag_id=" + promo); !strings.Contains(got, "Sabonete Tag") || !strings.Contains(got, "Caneta Tag") {
		t.Fatalf("lista por tag: %s", got)
	}
	if got := nomes("/v1/produtos?tag_id=" + imp); got != "Sabonete Tag" {
		t.Fatalf("lista por tag importada: %s", got)
	}

	// relatórios de itens e de estoque
	for _, rel := range []string{"produtos", "estoque"} {
		g := gerarRel(t, c, "/v1/relatorios/"+rel+"?tag_id="+imp)
		if g.Total != 1 {
			t.Fatalf("%s por tag: %+v", rel, g)
		}
	}
	// o motor de relatórios responde a filtro de registro inexistente com 422 no campo (confere), como grupo_id e fornecedor_id
	expect(t, c.do("GET", "/v1/relatorios/estoque?tag_id="+uuid.NewString(), nil), 422)

	// produtos vendidos: a venda da variação conta pela tag do pai
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',951,$2,'2026-11-08',20,20,gen_random_uuid()::text FROM lojas WHERE id=$1`, b.loja, v.sitVen["Concretizada"]); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal,custo_unit)
 SELECT tenant_id,id,1,$2,'produto',2,10,20,4 FROM pedidos WHERE numero_venda=951 AND loja_id=$1`, b.loja, filho); err != nil {
		t.Fatal(err)
	}
	g := gerarRel(t, c, "/v1/relatorios/produtos-vendidos?de=2026-11-01&ate=2026-11-30&tag_id="+imp)
	if g.Total != 1 {
		t.Fatalf("produtos vendidos por tag do pai: %+v", g)
	}
	g = gerarRel(t, c, "/v1/relatorios/produtos-vendidos?de=2026-11-01&ate=2026-11-30&tag_id="+promo)
	if g.Total != 1 {
		t.Fatalf("produtos vendidos por outra tag: %+v", g)
	}

	// condição «compraram produtos com a tag» no público do marketing
	r = c.do("POST", "/v1/marketing/publicos/contar", map[string]any{"combinar": "e", "condicoes": []any{map[string]any{"tipo": "tag_produto", "id": imp, "meses": 120}}})
	expect(t, r, 200)
	expect(t, outra.do("POST", "/v1/marketing/publicos/contar", map[string]any{"combinar": "e", "condicoes": []any{map[string]any{"tipo": "tag_produto", "id": imp, "meses": 12}}}), 404)

	// apagar a tag solta os vínculos
	expect(t, c.do("DELETE", "/v1/produtos/tags/"+imp, nil), 204)
	expect(t, c.do("DELETE", "/v1/produtos/tags/"+imp, nil), 404)
	r = c.do("GET", "/v1/produtos/"+pai+"/tags", nil)
	if tamanho(r) != 1 {
		t.Fatalf("vínculo da tag apagada: %s", r.Body)
	}
	var sobra int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM item_tag_vinculos WHERE etiqueta_id=$1`, imp).Scan(&sobra); err != nil || sobra != 0 {
		t.Fatalf("vínculos soltos: %d %v", sobra, err)
	}
}

func TestIsolamentoTagsProduto(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Tags Isolamento A")
	h.empresa("Tags Isolamento B")
	b := carregarBase(t, a)
	r := a.do("POST", "/v1/produtos/tags", map[string]any{"nome": "Só da A"})
	expect(t, r, 201)
	r2 := a.do("POST", "/v1/produtos", produto(b, "Item Tag Iso", nil))
	expect(t, r2, 201)
	expect(t, a.do("PUT", "/v1/produtos/"+r2.M()["id"].(string)+"/tags", map[string]any{"tags": []string{r.M()["id"].(string)}}), 200)

	var outra uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), "SELECT id FROM tenants WHERE nome='Tags Isolamento B'").Scan(&outra); err != nil {
		t.Fatal(err)
	}
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: outra})
	if err := h.api.Tx(ctx, func(tx pgx.Tx) error {
		for _, tabela := range []string{"item_tags", "item_tag_vinculos"} {
			var total int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+tabela).Scan(&total); err != nil {
				return err
			}
			if total != 0 {
				return fmt.Errorf("%s expôs %d registros", tabela, total)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func tamanho(r resp) int {
	var l []any
	r.JSON(&l)
	return len(l)
}
