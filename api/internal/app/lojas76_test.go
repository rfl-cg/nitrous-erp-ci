package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type pagina76 struct {
	Items []struct {
		ID, Total string
		LojaNome  string `json:"loja_nome"`
	} `json:"items"`
	Total     int    `json:"total"`
	Soma      string `json:"soma"`
	Situacoes []struct {
		Quantidade int    `json:"quantidade"`
		Total      string `json:"total"`
	} `json:"situacoes"`
}

func (p pagina76) ids() []string {
	out := []string{}
	for _, it := range p.Items {
		out = append(out, it.ID)
	}
	slices.Sort(out)
	return out
}

func ids76(v ...string) []string { slices.Sort(v); return v }

func listar76(t *testing.T, c *client, caminho string) pagina76 {
	t.Helper()
	r := c.do("GET", caminho, nil)
	expect(t, r, 200)
	var p pagina76
	r.JSON(&p)
	return p
}

func orcamento76(t *testing.T, c *client, x cenarioVenda, valor string) string {
	t.Helper()
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": valor}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// LOJAS-76: a lista de vendas e de orçamentos aceita «todas», sempre presa às lojas que a pessoa pode ver.
func TestVendasTodasAsLojas(t *testing.T) {
	h := setup(t)
	s := novoCenarioLojas(t, h, "Lojas 76 Lista")
	x := montarVendas(t, s.admin)
	a := orcamento76(t, s.admin, x, "10,00")
	b := orcamento76(t, s.adminB, x, "25,00")

	// o padrão segue a loja atual
	if p := listar76(t, s.admin, "/v1/orcamentos"); !slices.Equal(p.ids(), []string{a}) || p.Soma != "10.00" {
		t.Fatalf("sem loja_id vale a loja atual: %+v", p)
	}
	for nome, c := range map[string]*client{"administrador": s.admin, "com as duas lojas": s.ambas} {
		p := listar76(t, c, "/v1/orcamentos?loja_id=todas")
		if p.Total != 2 || p.Soma != "35.00" || !slices.Equal(p.ids(), ids76(a, b)) {
			t.Fatalf("%s: esperava as duas lojas somadas: %+v", nome, p)
		}
		if len(p.Situacoes) != 1 || p.Situacoes[0].Quantidade != 2 || p.Situacoes[0].Total != "35.00" {
			t.Fatalf("%s: o resumo por situação soma as duas lojas: %+v", nome, p.Situacoes)
		}
		for _, it := range p.Items {
			if it.LojaNome == "" || (it.ID == b) != (it.LojaNome == "Filial B") {
				t.Fatalf("%s: cada linha diz a loja dela: %+v", nome, p.Items)
			}
		}
	}
	// quem só tem a loja A nunca vê a B: nem na lista, nem no total, nem na soma, nem pedindo a B
	p := listar76(t, s.soA, "/v1/orcamentos?loja_id=todas")
	if p.Total != 1 || p.Soma != "10.00" || !slices.Equal(p.ids(), []string{a}) || len(p.Situacoes) != 1 || p.Situacoes[0].Total != "10.00" {
		t.Fatalf("restrito à loja A: %+v", p)
	}
	ehProblema403(t, s.soA.do("GET", "/v1/orcamentos?loja_id="+s.lojaB, nil), "loja sem acesso")
	if v := listar76(t, s.soA, "/v1/vendas?loja_id=todas"); v.Total != 0 {
		t.Fatalf("não há vendas: %+v", v)
	}
	// outra empresa não enxerga nada desta
	outra, _ := h.empresa("Lojas 76 Outra")
	if p := listar76(t, outra, "/v1/orcamentos?loja_id=todas"); p.Total != 0 {
		t.Fatalf("isolamento entre empresas: %+v", p)
	}

	// o MCP usa o mesmo service: a chave vê as lojas de quem a criou
	for nome, caso := range map[string]struct {
		c    *client
		quer []string
	}{"restrito": {s.soA, []string{a}}, "administrador": {s.admin, ids76(a, b)}} {
		ses := h.sessaoMCP(t, caso.c, "mcp:read")
		res, err := ses.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_orcamentos", Arguments: map[string]any{"loja_id": "todas"}})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %s", nome, err, textoMCP(res))
		}
		bruto, _ := json.Marshal(res.StructuredContent)
		var m pagina76
		if err := json.Unmarshal(bruto, &m); err != nil || !slices.Equal(m.ids(), caso.quer) || m.Total != len(caso.quer) {
			t.Fatalf("%s: MCP %v %s", nome, err, bruto)
		}
	}

	// o agrupado nasceria na loja atual: documento de outra loja não se agrupa
	b2 := orcamento76(t, s.adminB, x, "5,00")
	r := s.admin.do("POST", "/v1/orcamentos/agrupar", map[string]any{"ids": []string{b, b2}})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Filial B") || strings.Contains(string(r.Body), "no topo") {
		t.Fatalf("a recusa diz a loja, sem falar de tela: %s", r.Body)
	}
	r = s.admin.do("POST", "/v1/orcamentos/agrupar", map[string]any{"ids": []string{a, b}})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Documentos de lojas diferentes não podem ser agrupados") {
		t.Fatalf("de duas lojas, a recusa diz que não se agrupam: %s", r.Body)
	}
	expect(t, s.adminB.do("POST", "/v1/orcamentos/agrupar", map[string]any{"ids": []string{b, b2}}), 201)
}

// LOJAS-76: `decido` traz só o que a pessoa decide, e o total não depende do tamanho da página.
func TestAprovacoesQueEuDecido(t *testing.T) {
	h := setup(t)
	s := novoCenarioLojas(t, h, "Lojas 76 Aprovacoes")
	x := montarVendas(t, s.admin)
	expect(t, s.admin.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "10,00", "ativo": true}), 200)
	perms := []string{"alcada.aprovar", "alcada.ver", "vendas.*"}
	soA := usuarioComLojas(t, h, s.admin, "Aprova A", perms, []string{s.lojaA})
	ambas := usuarioComLojas(t, h, s.admin, "Aprova Ambas", perms, []string{s.lojaA, s.lojaB})
	solicitar(t, s.admin, "venda", orcamento76(t, s.admin, x, "20,00"))
	segundo := solicitar(t, s.admin, "venda", orcamento76(t, s.admin, x, "30,00"))
	solicitar(t, s.adminB, "venda", orcamento76(t, s.adminB, x, "40,00"))

	ler := func(c *client, q string) (total, itens int) {
		t.Helper()
		var p struct {
			Total int `json:"total"`
			Items []struct {
				PodeDecidir bool `json:"pode_decidir"`
			} `json:"items"`
		}
		r := c.do("GET", "/v1/aprovacoes?decido=true"+q, nil)
		expect(t, r, 200)
		r.JSON(&p)
		for _, it := range p.Items {
			if !it.PodeDecidir {
				t.Fatalf("veio o que a pessoa não decide: %s", r.Body)
			}
		}
		return p.Total, len(p.Items)
	}
	confere := func(nome string, c *client, q string, total, itens int) {
		t.Helper()
		if a, b := ler(c, q); a != total || b != itens {
			t.Fatalf("%s: total %d e %d itens, veio %d e %d", nome, total, itens, a, b)
		}
	}
	confere("duas lojas", ambas, "&per_page=1", 3, 1)
	confere("segunda página", ambas, "&per_page=2&page=2", 3, 1)
	confere("além do fim", ambas, "&per_page=2&page=9", 3, 0)
	confere("só a loja A", soA, "", 2, 2)
	confere("quem pediu não decide", s.admin, "", 0, 0) // o administrador pediu os três, nas duas lojas
	expect(t, ambas.do("POST", "/v1/aprovacoes/"+segundo+"/rejeitar", map[string]any{"motivo": "Sem margem"}), 200)
	confere("depois de decidir", ambas, "", 2, 2)
}

// LOJAS-76: o número se repete entre as lojas; a ordem tem de ser total, senão as páginas e a exportação repetem um documento e
// perdem outro. Mesma data e mesmo número: o id desempata, do maior para o menor.
func TestVendasTodasAsLojasPaginaSemRepetir(t *testing.T) {
	h := setup(t)
	s := novoCenarioLojas(t, h, "Lojas 76 Paginas")
	x := montarVendas(t, s.admin)
	pares := func(x cenarioVenda, n int) (quer []string) {
		for range n {
			par := []string{orcamento76(t, s.admin, x, "10,00"), orcamento76(t, s.adminB, x, "25,00")}
			slices.Sort(par)
			quer = append([]string{par[1], par[0]}, quer...) // número maior primeiro; no empate, o id maior
		}
		return quer
	}
	paginas := func(q string, n int) (veio []string) {
		for p := 1; p <= n; p++ {
			for _, it := range listar76(t, s.admin, fmt.Sprintf("/v1/orcamentos?loja_id=todas&per_page=1&page=%d%s", p, q)).Items {
				veio = append(veio, it.ID)
			}
		}
		return veio
	}
	quer := pares(x, 5)
	if veio := paginas("", 10); !slices.Equal(veio, quer) {
		t.Fatalf("ordem das páginas:\nveio %v\nquer %v", veio, quer)
	}
	// o caminho que tolera erro de digitação (poucos resultados) usa a mesma ordem
	r := s.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Quitanda Alvorada"})
	expect(t, r, 201)
	x.cliente = r.M()["id"].(string)
	raros := pares(x, 2)
	if veio := paginas("&q=alvorada", 4); !slices.Equal(veio, raros) {
		t.Fatalf("ordem das páginas na busca:\nveio %v\nquer %v", veio, raros)
	}
}

// LOJAS-76: «todas» em /vendas com vendas das duas lojas, junto do escopo «só os meus» e a loja de outra empresa.
func TestVendasTodasAsLojasEscopoEOutraEmpresa(t *testing.T) {
	h := setup(t)
	s := novoCenarioLojas(t, h, "Lojas 76 Escopo")
	x := montarVendas(t, s.admin)
	r := s.admin.do("POST", "/v1/servicos", map[string]any{"nome": "Instalação", "custo": "1", "valor_venda": "10,00",
		"lojas": []map[string]any{{"loja_id": s.lojaA}, {"loja_id": s.lojaB}}})
	expect(t, r, 201)
	servico := r.M()["id"].(string)
	vender := func(c *client, valor string) string {
		t.Helper()
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
			"itens": []map[string]any{{"item_id": servico, "quantidade": "1", "valor_unit": valor}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	va, vb := vender(s.admin, "10,00"), vender(s.adminB, "25,00")
	p := listar76(t, s.admin, "/v1/vendas?loja_id=todas")
	if p.Total != 2 || p.Soma != "35.00" || !slices.Equal(p.ids(), ids76(va, vb)) {
		t.Fatalf("vendas das duas lojas: %+v", p)
	}
	if p := listar76(t, s.soA, "/v1/vendas?loja_id=todas"); p.Total != 1 || p.Soma != "10.00" || !slices.Equal(p.ids(), []string{va}) {
		t.Fatalf("restrito à loja A: %+v", p)
	}

	// «só os meus» continua valendo com «todas»: a pessoa vê os dela nas duas lojas e nada de outra pessoa
	meu := vender(s.ambas, "7,00")
	var me map[string]any
	s.ambas.do("GET", "/v1/auth/me", nil).JSON(&me)
	ctx := context.Background()
	var tenant string
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id::text FROM lojas WHERE id = $1`, s.lojaA).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE pedidos SET vendedor_id = $1 WHERE id = $2`, []any{me["funcionario_id"], vb}},
		{`INSERT INTO escopos_registro (tenant_id, sujeito_tipo, sujeito_id, dominio, operacao, nivel, papel_regra)
			VALUES ($1, 'usuario', $2, 'vendas', '*', 'proprio', 'concede')`, []any{tenant, me["user_id"]}},
		{`UPDATE acesso_config SET modo = '{"vendas":"ativo"}'::jsonb WHERE tenant_id = $1`, []any{tenant}},
	} {
		if _, err := h.db.Sys.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	if p := listar76(t, s.ambas, "/v1/vendas?loja_id=todas"); p.Total != 2 || p.Soma != "32.00" || !slices.Equal(p.ids(), ids76(meu, vb)) {
		t.Fatalf("só os meus em todas as lojas: %+v", p)
	}

	// a loja desta empresa, pedida por outra: nada (RLS), inclusive para quem não tem restrição de loja
	outra, _ := h.empresa("Lojas 76 Vizinha")
	for _, q := range []string{s.lojaB, "todas"} {
		if p := listar76(t, outra, "/v1/vendas?loja_id="+q); p.Total != 0 || p.Soma != "0.00" {
			t.Fatalf("outra empresa com loja_id=%s: %+v", q, p)
		}
	}
}
