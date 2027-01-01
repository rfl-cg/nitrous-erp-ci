package app_test

import (
	"strings"
	"testing"
	"time"

	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CRM-G03: previsão de vendas por mês e por vendedor (relatório «crm-previsao», widget «crm_previsao» e MCP). Sem tabela nova.

type cenarioPrevisao struct {
	cenarioRotas
	vend2     *client
	vend2ID   string
	mes, prox string // AAAA-MM do mês atual e do seguinte (America/Sao_Paulo)
}

func novoCenarioPrevisao(t *testing.T, h *harness, nome string) cenarioPrevisao {
	t.Helper()
	p := cenarioPrevisao{cenarioRotas: novoCenarioRotas(t, h, nome)}
	c := p.cenarioRotas
	p.vend, p.vendID = funcionarioComAcesso(t, h, c.x.admin, "Vendedor Previsao A", []string{"rotas.visitar", "cadastros.clientes.ver", "relatorios.vendas.ver"}, []string{c.x.lojaA})
	p.vend2, p.vend2ID = funcionarioComAcesso(t, h, c.x.admin, "Vendedor Previsao B", []string{"rotas.visitar", "cadastros.clientes.ver", "relatorios.vendas.ver"}, []string{c.x.lojaB})
	ad := c.x.admin
	hoje := relogioFixo(t).In(time.FixedZone("BRT", -3*3600))
	ini := time.Date(hoje.Year(), hoje.Month(), 1, 0, 0, 0, 0, time.UTC)
	p.mes, p.prox = ini.Format("2006-01"), ini.AddDate(0, 1, 0).Format("2006-01")
	dia := func(d time.Time) string { return d.Format("2006-01-02") }
	nova := func(titulo, vendedor, valor, etapa string, prob *int, prev string) string {
		body := map[string]any{"titulo": titulo, "cliente_id": c.clientes[0], "vendedor_id": vendedor, "valor": valor, "etapa_id": etapaDe(t, ad, etapa)}
		if prob != nil {
			body["probabilidade"] = *prob
		}
		if prev != "" {
			body["previsao"] = prev
		}
		r := ad.do("POST", "/v1/crm-campo/oportunidades", body)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	n90 := 90
	// vendedor A: proposta 30% (1000, último dia do mês) = 300 pipeline; negociação 60% (2000, dia 1) = 1200 melhor cenário
	nova("A proposta", p.vendID, "1000", "Proposta", nil, dia(ini.AddDate(0, 1, -1)))
	nova("A negociação", p.vendID, "2000", "Negociação", nil, dia(ini))
	// 90% no mês seguinte (450, compromisso); sem data (700) e vencida (100, mês anterior) ficam fora dos meses
	nova("A compromisso", p.vendID, "500", "Negociação", &n90, dia(ini.AddDate(0, 1, 0)))
	nova("A sem data", p.vendID, "700", "Proposta", nil, "")
	nova("A vencida", p.vendID, "100", "Proposta", nil, dia(ini.AddDate(0, 0, -1)))
	// ganha: não entra na previsão
	g := nova("A ganha", p.vendID, "9999", "Proposta", nil, dia(ini))
	expect(t, ad.do("POST", "/v1/crm-campo/oportunidades/"+g+"/mover", map[string]any{"etapa_id": etapaDe(t, ad, "Ganho")}), 200)
	// ligada a um pedido que já é venda (o 951 abaixo): sai da previsão para não contar duas vezes
	nova("A já vendida", p.vendID, "800", "Negociação", nil, dia(ini))
	// depois do último mês da previsão padrão
	nova("A longe", p.vendID, "50", "Proposta", nil, dia(ini.AddDate(0, 6, 0)))
	// vendedor B (loja B): negociação 60% de 1000 = 600
	nova("B negociação", p.vend2ID, "1000", "Negociação", nil, dia(ini.AddDate(0, 0, 14)))
	// meta de A no mês (5000) e venda de 400 no mês
	expect(t, ad.do("PUT", "/v1/crm-campo/metas/"+p.vendID, map[string]any{"mes": p.mes, "valor": "5000,00"}), 200)
	it := c.produtos(t, "Item Previsao")[0]
	c.vendaCampo(t, h, c.clientes[0], p.vendID, 951, 0, "400.00", it)
	sys := func(sql string, args ...any) {
		if _, err := h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	sys(`UPDATE crm_oportunidades o SET pedido_id = (SELECT id FROM pedidos WHERE tenant_id = o.tenant_id AND numero_venda = 951) WHERE titulo = 'A já vendida' AND tenant_id = (SELECT tenant_id FROM lojas WHERE id = $1)`, c.x.lojaA)
	// metas das lojas (sem vendedor): a da loja A no mês (10000 > 5000 do vendedor) e a da loja B daqui a 2 meses (sem oportunidade)
	meta := func(loja string, mes time.Time, valor string) {
		sys(`INSERT INTO metas_venda(id, tenant_id, loja_id, mes, valor) SELECT gen_random_uuid(), tenant_id, id, $2::date, $3::numeric FROM lojas WHERE id = $1`, loja, mes, valor)
	}
	meta(c.x.lojaA, ini, "10000")
	meta(c.x.lojaB, ini.AddDate(0, 2, 0), "3000")
	return p
}

func TestCRMPrevisaoPorMesEVendedor(t *testing.T) {
	h := setup(t)
	p := novoCenarioPrevisao(t, h, "CRM G03 Previsao")
	ad := p.x.admin
	cols := "&colunas=mes,vendedor,qtd,valor,compromisso,melhor_cenario,pipeline,ponderado,realizado,projetado,meta,pct_meta"
	linhas, r := relMapas(t, ad, "/v1/relatorios/crm-previsao?x=1"+cols)
	if len(linhas) != 3 {
		t.Fatalf("linhas: %v", linhas)
	}
	num := func(v string) string { return strings.TrimSuffix(v, ".00") }
	conf := func(l map[string]string, esperado map[string]string) {
		t.Helper()
		for k, v := range esperado {
			if num(l[k]) != v {
				t.Fatalf("%s=%q esperado %q em %v", k, l[k], v, l)
			}
		}
	}
	// ordem: mês, depois vendedor
	conf(linhas[0], map[string]string{"mes": p.mes, "vendedor": "Usuário Vendedor Previsao A", "qtd": "2", "valor": "3000", "compromisso": "0", "melhor_cenario": "1200", "pipeline": "300", "ponderado": "1500", "realizado": "400", "projetado": "1900", "meta": "5000", "pct_meta": "38.0"})
	conf(linhas[1], map[string]string{"mes": p.mes, "vendedor": "Usuário Vendedor Previsao B", "qtd": "1", "ponderado": "600", "melhor_cenario": "600", "meta": "0", "pct_meta": ""})
	conf(linhas[2], map[string]string{"mes": p.prox, "vendedor": "Usuário Vendedor Previsao A", "qtd": "1", "compromisso": "450", "ponderado": "450"})
	if cartaoDe(t, r, "Sem data prevista")["valor"] != "1" || !strings.Contains(cartaoDe(t, r, "Sem data prevista")["detalhe"].(string), "700") {
		t.Fatalf("sem data: %v", r.Cartoes)
	}
	cartaoDe(t, r, "Previsão vencida") // a do mês anterior (e as do mês já passadas de hoje)
	if cartaoDe(t, r, "Depois do período")["valor"] != "1" {
		t.Fatalf("depois do período: %v", r.Cartoes)
	}
	// só por mês: soma os vendedores; a meta é a da loja (10000, maior que os 5000 do vendedor) e o mês só com meta aparece
	linhas, _ = relMapas(t, ad, "/v1/relatorios/crm-previsao?agrupar=mes"+cols)
	if len(linhas) != 3 {
		t.Fatalf("por mês: %v", linhas)
	}
	conf(linhas[0], map[string]string{"mes": p.mes, "qtd": "3", "ponderado": "2100", "realizado": "400", "projetado": "2500", "meta": "10000", "pct_meta": "25.0"})
	conf(linhas[2], map[string]string{"qtd": "0", "ponderado": "0", "meta": "3000", "pct_meta": "0.0"})
	// com vendedor filtrado, a meta é a dele
	if l, _ := relMapas(t, ad, "/v1/relatorios/crm-previsao?agrupar=mes&vendedor_id="+p.vendID+cols); len(l) != 2 || num(l[0]["meta"]) != "5000" {
		t.Fatalf("meta do vendedor: %v", l)
	}
	// o período limita os meses (só o seguinte) e confere a ordem
	linhas, _ = relMapas(t, ad, "/v1/relatorios/crm-previsao?de="+p.prox+"-01&ate="+p.prox+"-01"+cols)
	if len(linhas) != 1 || linhas[0]["mes"] != p.prox {
		t.Fatalf("só o mês seguinte: %v", linhas)
	}
	expect(t, ad.do("GET", "/v1/relatorios/crm-previsao?de="+p.prox+"-01&ate="+p.mes+"-01", nil), 422)
	expect(t, ad.do("GET", "/v1/relatorios/crm-previsao?de=2026-01-01&ate=2028-01-01", nil), 422)
	// o filtro de loja segue as lojas do vendedor
	linhas, _ = relMapas(t, ad, "/v1/relatorios/crm-previsao?loja_id="+p.x.lojaB+cols)
	if len(linhas) != 1 || linhas[0]["vendedor"] != "Usuário Vendedor Previsao B" {
		t.Fatalf("loja B: %v", linhas)
	}
}

func TestCRMPrevisaoEscopoEIsolamento(t *testing.T) {
	h := setup(t)
	p := novoCenarioPrevisao(t, h, "CRM G03 Escopo")
	cols := "&colunas=mes,vendedor,ponderado"
	// o vendedor só vê a própria previsão, mesmo pedindo outro vendedor
	linhas, _ := relMapas(t, p.vend, "/v1/relatorios/crm-previsao?vendedor_id="+p.vend2ID+cols)
	if len(linhas) != 2 || linhas[0]["vendedor"] != "Usuário Vendedor Previsao A" {
		t.Fatalf("vendedor A pediu o B: %v", linhas)
	}
	linhas, _ = relMapas(t, p.vend2, "/v1/relatorios/crm-previsao?x=1"+cols)
	if len(linhas) != 1 || linhas[0]["vendedor"] != "Usuário Vendedor Previsao B" {
		t.Fatalf("vendedor B: %v", linhas)
	}
	// o gestor filtra um vendedor
	linhas, _ = relMapas(t, p.x.admin, "/v1/relatorios/crm-previsao?vendedor_id="+p.vend2ID+cols)
	if len(linhas) != 1 || linhas[0]["vendedor"] != "Usuário Vendedor Previsao B" {
		t.Fatalf("gestor filtrando B: %v", linhas)
	}
	// sem o CRM de campo ou sem relatórios de vendas, não abre nem aparece
	semCRM, _ := funcionarioComAcesso(t, h, p.x.admin, "Previsao So Relatorio", []string{"relatorios.vendas.ver"}, []string{p.x.lojaA})
	expect(t, semCRM.do("GET", "/v1/relatorios/crm-previsao", nil), 403)
	if idEm(idsCatalogo(t, semCRM), "crm-previsao") || !idEm(idsCatalogo(t, p.vend), "crm-previsao") {
		t.Fatal("catálogo")
	}
	// outra empresa não enxerga nada, nem um vendedor da primeira
	o := novoCenarioPrevisao(t, h, "CRM G03 Outra")
	linhas, _ = relMapas(t, o.x.admin, "/v1/relatorios/crm-previsao?x=1"+cols)
	if len(linhas) != 3 {
		t.Fatalf("a outra empresa deveria ver só as dela: %v", linhas)
	}
	// o vendedor de outra empresa não existe para esta: o filtro recusa o id (422) em vez de devolver uma lista vazia
	expect(t, o.x.admin.do("GET", "/v1/relatorios/crm-previsao?vendedor_id="+p.vendID+cols, nil), 422)
}

func TestCRMPrevisaoPainelEMCP(t *testing.T) {
	h := setup(t)
	p := novoCenarioPrevisao(t, h, "CRM G03 Painel")
	ad := p.x.admin
	corpo := map[string]any{"de": diaMais(0), "ate": diaMais(0), "widgets": []any{widget("prev", "crm_previsao")}}
	r := painelDados(t, ad, corpo)["prev"]
	if r.Status != "ok" {
		t.Fatalf("widget: %s %s", r.Status, r.Mensagem)
	}
	itens := r.Dados["itens"].([]any)
	if len(itens) != 3 || itens[0].(map[string]any)["valor"] != "2500.00" || !strings.Contains(itens[0].(map[string]any)["secundario"].(string), "25.0%") || r.Dados["total"] != "2950.00" {
		t.Fatalf("widget: %v", r.Dados)
	}
	rv := painelDados(t, p.vend2, corpo)["prev"]
	if it := rv.Dados["itens"].([]any); len(it) != 1 || it[0].(map[string]any)["valor"] != "600.00" {
		t.Fatalf("widget do vendedor B: %v", rv.Dados)
	}
	semCRM, _ := funcionarioComAcesso(t, h, ad, "Painel Prev Sem CRM", []string{"relatorios.vendas.ver"}, []string{p.x.lojaA})
	if x := painelDados(t, semCRM, corpo)["prev"]; x.Status != "proibido" {
		t.Fatalf("sem CRM: %v", x)
	}
	// MCP: o mesmo relatório pelo catálogo
	s := h.sessaoMCPNome(t, ad, "Agente previsao")
	m, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "crm-previsao"}})
	if err != nil || m.IsError || !strings.Contains(textoMCP(m), "Vendedor Previsao A") {
		t.Fatalf("gerar_relatorio: %v %s", err, textoMCP(m))
	}
}
