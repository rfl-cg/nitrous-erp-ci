package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// gestaoclick-63: na loja com tabela própria, todo lugar que mostra ou sugere preço usa o dela e, quando o item não tem preço
// lá, o da tabela padrão (nunca 0,00 nem o preço de venda antigo do cadastro). Sem tabela própria, nada muda. Dados inventados.

// objetoDe procura, em qualquer profundidade da resposta, o objeto do item (campo id ou item_id).
func objetoDe(v any, id string) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		if x["id"] == id || x["item_id"] == id {
			return x
		}
		for _, f := range x {
			if m := objetoDe(f, id); m != nil {
				return m
			}
		}
	case []any:
		for _, f := range x {
			if m := objetoDe(f, id); m != nil {
				return m
			}
		}
	}
	return nil
}

func objetoDaResposta(t *testing.T, c *client, caminho, id string) map[string]any {
	t.Helper()
	r := c.do("GET", caminho, nil)
	expect(t, r, 200)
	var v any
	r.JSON(&v)
	m := objetoDe(v, id)
	if m == nil {
		t.Fatalf("%s: item %s não veio: %s", caminho, id, r.Body)
	}
	return m
}

func igualPreco(t *testing.T, onde string, veio any, quer string) {
	t.Helper()
	s, _ := veio.(string)
	if d, err := decimal.NewFromString(s); err != nil || !d.Equal(decimal.RequireFromString(quer)) {
		t.Fatalf("%s: %v, esperava %s", onde, veio, quer)
	}
}

// precoDaLinha é o preço marcado como padrão na tela do pedido e no aplicativo do vendedor.
func precoDaLinha(t *testing.T, onde string, item map[string]any) string {
	t.Helper()
	precos, _ := item["precos"].([]any)
	for _, p := range precos {
		if m := p.(map[string]any); m["padrao"] == true {
			return m["valor"].(string)
		}
	}
	t.Fatalf("%s: nenhum preço padrão em %v", onde, item)
	return ""
}

// superficies confere o preço do item em todas as telas e buscas de quem está na loja.
func superficies(t *testing.T, c *client, loja, id, codigo, quer string) {
	t.Helper()
	igualPreco(t, codigo+" na linha do pedido", precoDaLinha(t, "linha", objetoDaResposta(t, c, "/v1/vendas/item/"+id, id)), quer)
	igualPreco(t, codigo+" no aplicativo do vendedor", precoDaLinha(t, "campo", objetoDaResposta(t, c, "/v1/campo/catalogo?per_page=100", id)), quer)
	igualPreco(t, codigo+" no resolvedor", objetoDaResposta(t, c, "/v1/precos/resolver?item_id="+id+"&loja_id="+loja, id)["valor"], quer)
	igualPreco(t, codigo+" na busca de itens", objetoDaResposta(t, c, "/v1/itens/sugestoes?q="+codigo, id)["valor"], quer)
	igualPreco(t, codigo+" na lista de produtos", objetoDaResposta(t, c, "/v1/produtos?q="+codigo, id)["valor_venda"], quer)
	igualPreco(t, codigo+" no código de barras", objetoDaResposta(t, c, "/v1/itens/por-codigo?codigo="+codigo, id)["valor"], quer)
}

func (k *cenarioGC) naLoja(t *testing.T, loja string) *client {
	t.Helper()
	return sessaoNaLoja(t, k.h, k.c, loja)
}

// sessaoNaLoja abre outra sessão da mesma pessoa, na loja dada.
func sessaoNaLoja(t *testing.T, h *harness, c *client, loja string) *client {
	t.Helper()
	me := c.do("GET", "/v1/auth/me", nil)
	expect(t, me, 200)
	login := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": me.M()["email"], "senha": "senha-forte-123"})
	expect(t, login, 200)
	rf := h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": login.M()["refresh_token"], "loja_id": loja})
	expect(t, rf, 200)
	return &client{h: h, token: rf.M()["access_token"].(string)}
}

func TestPrecoNaLojaMigradaNuncaZera(t *testing.T) {
	k := novoCenarioGC(t, "GC Preço Telas")
	k.f.catalogoDeDuasLojas()
	k.conectar(t)
	concluiu(t, k.rodarCom(t, []string{"produtos"}, nil))
	un := k.idDe(t, `SELECT unidade_id::text FROM itens WHERE tenant_id = $1 AND codigo = 'REF01'`)
	padrao := k.idDe(t, `SELECT id::text FROM tabelas_preco WHERE tenant_id = $1 AND padrao`)
	duas := []map[string]any{{"loja_id": k.lojaA}, {"loja_id": k.lojaB}}
	naRDM := k.naLoja(t, k.lojaB)

	novo := k.c.do("POST", "/v1/produtos", produto(base{loja: k.lojaA, un: un}, "Produto Novo", map[string]any{"codigo": "NOVO1",
		"lojas": duas, "precos": []map[string]any{{"tabela_id": padrao, "valor": "15.00"}}}))
	expect(t, novo, 201)
	superficies(t, naRDM, k.lojaB, novo.M()["id"].(string), "NOVO1", "15.00")

	// produto migrado só da Luxus, editado na tela: o preço de venda do cadastro fica vazio e a RDM continua com preço
	agua := k.idDe(t, `SELECT id::text FROM itens WHERE tenant_id = $1 AND codigo = 'AGUA1' AND deleted_at IS NULL`)
	expect(t, k.c.do("PUT", "/v1/produtos/"+agua, produto(base{loja: k.lojaA, un: un}, "Água Mineral", map[string]any{"codigo": "AGUA1",
		"lojas": duas, "precos": []map[string]any{{"tabela_id": padrao, "valor": "3.50"}}})), 200)
	superficies(t, naRDM, k.lojaB, agua, "AGUA1", "3.50")

	// e quem tem preço próprio na RDM segue com ele
	lata := k.idDe(t, `SELECT id::text FROM itens WHERE tenant_id = $1 AND codigo = 'REF01' AND deleted_at IS NULL`)
	superficies(t, naRDM, k.lojaB, lata, "REF01", "32.00")
	superficies(t, k.naLoja(t, k.lojaA), k.lojaA, lata, "REF01", "30.00")

	// pedido: sem preço digitado sai o preço da loja; sem preço nenhum, a linha é recusada (0 só se for digitado)
	semPreco := k.c.do("POST", "/v1/produtos", produto(base{loja: k.lojaA, un: un}, "Produto Sem Preço", map[string]any{"codigo": "SEM1", "lojas": duas, "precos": []map[string]any{}}))
	expect(t, semPreco, 201)
	execSys(t, k.h, `DELETE FROM item_precos WHERE item_id = $1`, semPreco.M()["id"])
	execSys(t, k.h, `UPDATE itens SET valor_venda = NULL WHERE id = $1`, semPreco.M()["id"])
	cli := k.c.do("POST", "/v1/clientes", map[string]any{"nome": "Cliente Preço", "tipo_pessoa": "PF"})
	expect(t, cli, 201)
	pedido := func(item any, extra map[string]any) resp {
		linha := map[string]any{"item_id": item, "quantidade": "1"}
		for c, v := range extra {
			linha[c] = v
		}
		return naRDM.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cli.M()["id"], "data": diaRelogio(0), "condicao": "avista", "itens": []map[string]any{linha}})
	}
	r := pedido(agua, nil)
	expect(t, r, 201)
	igualPreco(t, "linha gravada", r.M()["itens"].([]any)[0].(map[string]any)["valor_unit"], "3.50")
	r = pedido(semPreco.M()["id"], nil)
	if r.Status != 422 || !strings.Contains(string(r.Body), "não tem preço cadastrado") {
		t.Fatalf("linha sem preço: %d %s", r.Status, r.Body)
	}
	expect(t, pedido(semPreco.M()["id"], map[string]any{"valor_unit": "0.00"}), 201)
}

// tabelaPropriaNoBanco cria, como a migração faz, a tabela própria de uma loja com preço só para o item dado.
func tabelaPropriaNoBanco(t *testing.T, h *harness, tenant, loja, item, valor string) {
	t.Helper()
	id := uuid.NewString()
	execSys(t, h, `INSERT INTO tabelas_preco (id, tenant_id, nome, forma_utilizacao) VALUES ($1, $2, 'Preço da loja (teste)', 'regras')`, id, tenant)
	execSys(t, h, `INSERT INTO tabela_preco_lojas (tenant_id, tabela_id, loja_id) VALUES ($1, $2, $3)`, tenant, id, loja)
	execSys(t, h, `INSERT INTO tabela_preco_regras (tenant_id, tabela_id, escopo, tipo_ajuste, valor, prioridade) VALUES ($1, $2, 'geral', 'percentual', 0, -1000)`, tenant, id)
	execSys(t, h, `INSERT INTO item_precos (tenant_id, item_id, tabela_id, valor) VALUES ($1, $2, $3, $4::numeric)`, tenant, item, id, valor)
}

func tenantDoItem(t *testing.T, h *harness, item string) string {
	t.Helper()
	var id string
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT tenant_id::text FROM itens WHERE id = $1`, item).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPrecoNaLojaNotaECampanha(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Preço Nota e Campanha")
	x := montarFiscal(t, c)
	nota := func() any {
		t.Helper()
		r := c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "1", ""))
		expect(t, r, 201)
		return r.M()["itens"].([]any)[0].(map[string]any)["valor_unit"]
	}
	campanha := func(nome string) map[string]any {
		t.Helper()
		r := c.do("POST", "/v1/marketing/campanhas", map[string]any{"nome": nome, "assunto": "Ofertas", "combinar": "e", "condicoes": []any{}, "loja_id": x.b.loja,
			"blocos": []any{map[string]any{"tipo": "produtos", "produtos": []string{x.arroz}, "congelar_preco": true}}})
		expect(t, r, 200)
		return r.M()["blocos"].([]any)[0].(map[string]any)["precos_congelados"].(map[string]any)[x.arroz].(map[string]any)
	}
	busca := func() any { return objetoDaResposta(t, c, "/v1/itens/sugestoes?q=Arroz", x.arroz)["valor"] }

	// com uma tabela só, o que se via antes continua: guarda os valores de hoje
	notaAntes, buscaAntes, campanhaAntes := nota(), busca(), campanha("Antes")["por"]
	lista := objetoDaResposta(t, c, "/v1/produtos?q=Arroz", x.arroz)["valor_venda"]
	igualPreco(t, "lista sem tabela própria mostra o preço da tabela padrão", lista, "15.60")

	tabelaPropriaNoBanco(t, h, tenantDoItem(t, h, x.arroz), x.b.loja, x.arroz, "17.00")
	igualPreco(t, "nota avulsa", nota(), "17.00")
	igualPreco(t, "busca da nota", busca(), "17.00")
	igualPreco(t, "lista de produtos", objetoDaResposta(t, c, "/v1/produtos?q=Arroz", x.arroz)["valor_venda"], "17.00")
	depois := campanha("Depois")
	igualPreco(t, "campanha (de)", depois["de"], "17.00")
	igualPreco(t, "campanha (por)", depois["por"], "17.00")
	for onde, v := range map[string]any{"nota": notaAntes, "busca": buscaAntes, "campanha": campanhaAntes} {
		if s, _ := v.(string); s == "" || s == "17.00" || s == "0.00" {
			t.Fatalf("%s antes da tabela própria: %v", onde, v)
		}
	}
}

func TestPrecoNaLojaNoAtendimentoPorIA(t *testing.T) {
	c := empresaIA(t, setup(t), "IA Preço da Loja", true)
	tabelaPropriaNoBanco(t, c.h, c.tenant.String(), c.cen.b.loja, c.cen.arroz, "14.00")
	c.escrever(t, c.contato, "Quanto custa o arroz?")
	saidas := strings.Join(c.saidasIA(t), "\n")
	if !strings.Contains(saidas, "14,00") || strings.Contains(saidas, "15,60") {
		t.Fatalf("o cliente deveria receber o preço da loja: %q", saidas)
	}
}
