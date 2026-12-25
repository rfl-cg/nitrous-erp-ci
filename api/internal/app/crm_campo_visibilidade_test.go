package app_test

import (
	"fmt"
	"strings"
	"testing"
)

// Decisão do orquestrador (17/12/2026): bônus e valores de OUTRO vendedor só com «editar metas» ou «comissões de todos»; a restrição
// de lojas vale na positivação, nos clientes não cobertos e no ranking, como no painel.

func TestCRMMetasValoresDeOutrosVendedores(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Visibilidade")
	eu, euID := funcionarioComAcesso(t, h, c.x.admin, "Vendedor Ver Meta", []string{"rotas.visitar", "rotas.ver"}, []string{c.x.lojaA})
	editor, _ := funcionarioComAcesso(t, h, c.x.admin, "Editor Metas", []string{"rotas.ver", "vendas.metas.ver", "vendas.metas.editar"}, []string{c.x.lojaA})
	comissoes, _ := funcionarioComAcesso(t, h, c.x.admin, "Gestor Comissoes", []string{"rotas.ver", "vendas.comissoes.todos"}, []string{c.x.lojaA})
	mes := diaRelogio(0)[:7]
	def := map[string]any{"mes": mes, "valor": "1000,00", "bonus_mix": "100,00", "bonus_meta": "200,00"}
	expect(t, editor.do("PUT", "/v1/crm-campo/metas/"+c.vendID, def), 200)
	expect(t, editor.do("PUT", "/v1/crm-campo/metas/"+euID, def), 200)
	it := c.produtos(t, "Item Visibilidade")[0]
	c.vendaCampo(t, h, c.clientes[0], c.vendID, 970, 0, "400.00", it)
	c.vendaCampo(t, h, c.clientes[1], euID, 971, 0, "300.00", it)
	c.vendaCampo(t, h, c.clientes[0], c.vendID, 972, 35, "1000.00", it) // histórico: gera a sugestão (1.100,00)

	bonus := func(cli *client, vend string) (string, string) {
		r := cli.do("GET", "/v1/crm-campo/metas/"+vend+"?mes="+mes, nil)
		expect(t, r, 200)
		m := r.M()
		return fmt.Sprint(m["bonus_mix"]), fmt.Sprint(m["bonus_meta"])
	}
	// o vendedor vê o próprio bônus, não o do colega; o gestor só com «ver rotas» também não
	if bm, bt := bonus(eu, euID); bm != "100.00" || bt != "200.00" {
		t.Fatalf("o vendedor deveria ver o próprio bônus: %s %s", bm, bt)
	}
	for nome, cli := range map[string]*client{"vendedor": eu, "gestor sem permissão": c.soVer, "gestor de rotas": c.ger} {
		if bm, bt := bonus(cli, c.vendID); bm != "" || bt != "" {
			t.Fatalf("%s viu o bônus de outro vendedor: %q %q", nome, bm, bt)
		}
	}
	for nome, cli := range map[string]*client{"editor de metas": editor, "comissões de todos": comissoes} {
		if bm, bt := bonus(cli, c.vendID); bm != "100.00" || bt != "200.00" {
			t.Fatalf("%s deveria ver o bônus: %q %q", nome, bm, bt)
		}
	}

	// a meta de valor e a sugestão (média das vendas do vendedor) também são valores de outro vendedor
	valores := func(cli *client, vend string) (any, any) {
		r := cli.do("GET", "/v1/crm-campo/metas/"+vend+"?mes="+mes, nil)
		expect(t, r, 200)
		m := r.M()
		sg, _ := m["sugestao"].(map[string]any)
		return m["valor"], sg["valor"]
	}
	if v, sg := valores(c.ger, c.vendID); v != nil || sg != nil {
		t.Fatalf("sugestão ou meta vazaram: %v %v", v, sg)
	}
	if v, _ := valores(eu, euID); v != "1000.00" {
		t.Fatalf("o vendedor deveria ver a própria meta de valor: %v", v)
	}
	if v, _ := valores(editor, c.vendID); v != "1000.00" {
		t.Fatalf("o editor deveria ver a meta de valor: %v", v)
	}
	if _, sg := valores(editor, c.vendID); sg != "1100.00" {
		t.Fatalf("o editor deveria ver a sugestão: %v", sg)
	}

	// ranking: o detalhe dos outros só com as mesmas permissões; o vendedor vê o próprio e a posição dos colegas
	detalhes := func(cli *client) map[string]bool {
		r := cli.do("GET", "/v1/crm-campo/metas?mes="+mes, nil)
		expect(t, r, 200)
		var rk struct {
			Ranking []struct {
				Nome      string
				Voce      bool
				PctVendas *int `json:"pct_vendas"`
				Detalhe   map[string]any
			}
		}
		r.JSON(&rk)
		if len(rk.Ranking) != 2 {
			t.Fatalf("ranking: %s", r.Body)
		}
		out := map[string]bool{}
		for _, l := range rk.Ranking {
			if l.PctVendas == nil {
				t.Fatalf("o percentual de %s sumiu: %s", l.Nome, r.Body)
			}
			out[strings.TrimPrefix(l.Nome, "Usuário ")] = l.Detalhe != nil
		}
		return out
	}
	const nomeOutro, nomeEu = "Vendedor Rota", "Vendedor Ver Meta"
	if d := detalhes(eu); !d[nomeEu] || d[nomeOutro] {
		t.Fatalf("o vendedor vê só o próprio detalhe: %v", d)
	}
	for nome, cli := range map[string]*client{"gestor sem permissão": c.soVer, "gestor de rotas": c.ger} {
		if d := detalhes(cli); d[nomeEu] || d[nomeOutro] {
			t.Fatalf("%s viu o detalhe dos vendedores: %v", nome, d)
		}
	}
	for nome, cli := range map[string]*client{"editor de metas": editor, "comissões de todos": comissoes} {
		if d := detalhes(cli); !d[nomeEu] || !d[nomeOutro] {
			t.Fatalf("%s deveria ver o detalhe dos vendedores: %v", nome, d)
		}
	}
}

func TestCRMRestricaoDeLojasNaPositivacaoENoRanking(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Lojas")
	_, vendB := funcionarioComAcesso(t, h, c.x.admin, "Vendedor Filial B", []string{"rotas.visitar"}, []string{c.x.lojaB})
	ambas, _ := funcionarioComAcesso(t, h, c.x.admin, "Gerente Ambas", []string{"rotas.ver", "vendas.metas.editar"}, []string{c.x.lojaA, c.x.lojaB})
	restrito, _ := funcionarioComAcesso(t, h, c.x.admin, "Gerente So A", []string{"rotas.ver", "vendas.metas.editar"}, []string{c.x.lojaA})
	r := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Filial B", "vendedor_id": vendB,
		"enderecos": []map[string]any{{"principal": true, "logradouro": "Rua B", "numero": "1", "bairro": "Centro", "cidade": "Salvador", "uf": "BA"}}})
	expect(t, r, 201)
	cliB := r.M()["id"].(string)
	// a única venda do vendedor da filial B é na filial B
	c.vendaCampoEm(t, h, c.x.lojaB, cliB, vendB, 980, 0, "250.00", c.produtos(t, "Item Lojas")[0])

	var rk struct{ Ranking []struct{ Nome string } }
	nomes := func(cli *client) string {
		r := cli.do("GET", "/v1/crm-campo/metas?mes="+diaRelogio(0)[:7], nil)
		expect(t, r, 200)
		r.JSON(&rk)
		var ns []string
		for _, l := range rk.Ranking {
			ns = append(ns, l.Nome)
		}
		return strings.Join(ns, "|")
	}
	if n := nomes(ambas); !strings.Contains(n, "Filial B") {
		t.Fatalf("quem acessa a filial B deveria ver o vendedor dela no ranking: %s", n)
	}
	if n := nomes(restrito); strings.Contains(n, "Filial B") {
		t.Fatalf("o ranking listou o vendedor de uma loja que o gestor não acessa: %s", n)
	}

	positivados := func(cli *client) float64 {
		r := cli.do("GET", "/v1/crm-campo/positivacao?vendedor_id="+vendB, nil)
		expect(t, r, 200)
		var res struct{ Vendedores []map[string]any }
		r.JSON(&res)
		if len(res.Vendedores) != 1 {
			t.Fatalf("positivação: %s", r.Body)
		}
		return res.Vendedores[0]["positivados"].(float64)
	}
	if p := positivados(ambas); p != 1 {
		t.Fatalf("quem acessa a filial B deveria ver a compra: %v", p)
	}
	if p := positivados(restrito); p != 0 {
		t.Fatalf("a positivação contou venda de loja que o gestor não acessa: %v", p)
	}
	// clientes não cobertos: sem acesso à filial B, a compra de lá não cobre o cliente
	cobertos := func(cli *client) int {
		var pg struct{ Total int }
		cli.do("GET", "/v1/crm-campo/positivacao/clientes?vendedor_id="+vendB, nil).JSON(&pg)
		return pg.Total
	}
	if a, b := cobertos(ambas), cobertos(restrito); a != 0 || b != 1 {
		t.Fatalf("não cobertos: com acesso %d (esperado 0), sem acesso %d (esperado 1)", a, b)
	}
}
