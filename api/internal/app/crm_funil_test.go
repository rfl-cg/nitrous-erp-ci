package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CRM-G09: relatórios e widgets do funil do CRM. Leitura pura sobre as oportunidades (sem tabela nova); o tempo em cada etapa
// vem do registro de auditoria dos movimentos.

type cenarioFunil struct {
	cenarioRotas
	vend2   *client // vendedor B, só na loja B
	vend2ID string
	// vendedor A: ganha (ganho), perdida (preço) e aberta (proposta); vendedor B: perdida direto da proposta e uma em negociação
	idsA1, idsA2 string
}

func relMapas(t *testing.T, c *client, path string) ([]map[string]string, relResp) {
	t.Helper()
	r := gerarRel(t, c, path)
	var out []map[string]string
	if len(r.Blocos) == 0 {
		return out, r
	}
	for _, l := range r.Blocos[0].Linhas {
		m := map[string]string{}
		for i, col := range r.Blocos[0].Colunas {
			m[col.ID] = l[i]
		}
		out = append(out, m)
	}
	return out, r
}

func cartaoDe(t *testing.T, r relResp, rotulo string) map[string]any {
	t.Helper()
	for _, c := range r.Cartoes {
		if c["rotulo"] == rotulo {
			return c
		}
	}
	t.Fatalf("sem cartão %q: %v", rotulo, r.Cartoes)
	return nil
}

func novoCenarioFunil(t *testing.T, h *harness, nome string) cenarioFunil {
	t.Helper()
	f := cenarioFunil{}
	f.cenarioRotas = novoCenarioRotas(t, h, nome)
	c := f.cenarioRotas
	// o vendedor comum do CRM também lê os relatórios de vendas
	f.vend, f.vendID = funcionarioComAcesso(t, h, c.x.admin, "Vendedor Funil", []string{"rotas.visitar", "cadastros.clientes.ver", "relatorios.vendas.ver"}, []string{c.x.lojaA})
	f.vend2, f.vend2ID = funcionarioComAcesso(t, h, c.x.admin, "Vendedor Funil B", []string{"rotas.visitar", "cadastros.clientes.ver", "relatorios.vendas.ver"}, []string{c.x.lojaB})
	ad := c.x.admin
	nova := func(titulo, cliente, vendedor, valor string, extra map[string]any) string {
		body := map[string]any{"titulo": titulo, "cliente_id": cliente, "vendedor_id": vendedor, "valor": valor}
		for k, v := range extra {
			body[k] = v
		}
		r := ad.do("POST", "/v1/crm-campo/oportunidades", body)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	mover := func(id, etapa string, extra map[string]any) {
		body := map[string]any{"etapa_id": etapaDe(t, ad, etapa)}
		for k, v := range extra {
			body[k] = v
		}
		expect(t, ad.do("POST", "/v1/crm-campo/oportunidades/"+id+"/mover", body), 200)
	}
	motivo := func(nome string) string {
		r := ad.do("POST", "/v1/motivos-perda", map[string]any{"nome": nome})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	precoID, concID := motivo("Preço alto"), motivo("Fechou com concorrente")
	a1 := nova("A1 gôndola", c.clientes[0], f.vendID, "1000", nil)
	mover(a1, "Negociação", nil)
	mover(a1, "Ganho", nil)
	a2 := nova("A2 linha de limpeza", c.clientes[1], f.vendID, "2000", nil)
	mover(a2, "Negociação", nil)
	mover(a2, "Perdido", map[string]any{"motivo_perda_id": precoID})
	nova("A3 vitrine", c.clientes[2], f.vendID, "500", map[string]any{"proxima_acao_em": diaMais(-2)})
	b1 := nova("B1 freezer", c.clientes[0], f.vend2ID, "4000", nil)
	mover(b1, "Perdido", map[string]any{"motivo_perda_id": concID})
	b2 := nova("B2 balcão", c.clientes[1], f.vend2ID, "300", nil)
	mover(b2, "Negociação", nil)
	f.idsA1, f.idsA2 = a1, a2

	// datas conhecidas: A1 nasceu há 10 dias, ficou 4 na proposta, 4 na negociação e ganhou há 2; A2 perdida há 7 dias
	sys := h.db.Sys
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		if _, err := sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE crm_oportunidades SET created_at = now() - interval '10 days', ganha_em = now() - interval '2 days' WHERE id = $1`, a1)
	exec(`UPDATE crm_oport_historico h SET
			entrou_em = CASE e.nome WHEN 'Proposta' THEN now() - interval '10 days' WHEN 'Negociação' THEN now() - interval '6 days' ELSE now() - interval '2 days' END,
			saiu_em = CASE e.nome WHEN 'Proposta' THEN now() - interval '6 days' WHEN 'Negociação' THEN now() - interval '2 days' END
		FROM crm_oport_etapas e WHERE e.id = h.etapa_id AND h.oportunidade_id = $1`, a1)
	exec(`UPDATE crm_oportunidades SET perdida_em = now() - interval '7 days' WHERE id = $1`, a2)
	return f
}

func TestCRMFunilConversaoETempo(t *testing.T) {
	h := setup(t)
	f := novoCenarioFunil(t, h, "CRM G09 Funil")
	ad := f.x.admin
	q := "?de=" + diaMais(-30) + "&ate=" + diaMais(0) + "&colunas=ordem,etapa,entraram,pct_total,pct_anterior,tempo_dias,agora_qtd,agora_valor"
	linhas, r := relMapas(t, ad, "/v1/relatorios/crm-funil"+q)
	if len(linhas) != 4 {
		t.Fatalf("etapas: %v", linhas)
	}
	por := map[string]map[string]string{}
	for _, l := range linhas {
		por[l["etapa"]] = l
	}
	esperado := map[string][4]string{ // passaram, % das criadas, % da anterior, tempo médio
		"Proposta":   {"5", "100.0", "", "0.8"},
		"Negociação": {"3", "60.0", "60.0", "1.3"},
		"Ganho":      {"1", "20.0", "", ""},
		"Perdido":    {"2", "40.0", "", ""},
	}
	for etapa, e := range esperado {
		l := por[etapa]
		if l["entraram"] != e[0] || l["pct_total"] != e[1] || l["pct_anterior"] != e[2] || l["tempo_dias"] != e[3] {
			t.Fatalf("%s: %v esperado %v", etapa, l, e)
		}
	}
	// a ordem do funil é a das etapas: abertas, ganho, perdido
	if linhas[0]["etapa"] != "Proposta" || linhas[1]["etapa"] != "Negociação" || linhas[2]["etapa"] != "Ganho" || linhas[3]["etapa"] != "Perdido" {
		t.Fatalf("ordem: %v", linhas)
	}
	if por["Proposta"]["agora_qtd"] != "1" || por["Proposta"]["agora_valor"] != "500" && por["Proposta"]["agora_valor"] != "500.00" {
		t.Fatalf("hoje na proposta: %v", por["Proposta"])
	}
	for rot, v := range map[string]string{"Criadas": "5", "Ganhas": "1", "Perdidas": "2", "Em aberto": "2"} {
		if cartaoDe(t, r, rot)["valor"] != v {
			t.Fatalf("cartão %s: %v", rot, cartaoDe(t, r, rot))
		}
	}
	if cartaoDe(t, r, "Taxa de ganho")["valor"] != "33.3%" || cartaoDe(t, r, "Ciclo até o ganho")["valor"] != "8.0 dias" {
		t.Fatalf("taxa/ciclo: %v", r.Cartoes)
	}
	// período sem nada criado: etapas zeradas, sem taxa
	linhas, r = relMapas(t, ad, "/v1/relatorios/crm-funil?de=2020-01-01&ate=2020-01-31&colunas=etapa,entraram")
	for _, l := range linhas {
		if l["entraram"] != "0" {
			t.Fatalf("período vazio: %v", linhas)
		}
	}
	for _, c := range r.Cartoes {
		if c["rotulo"] == "Taxa de ganho" {
			t.Fatalf("taxa sem fechamentos: %v", c)
		}
	}
	// ordenar por tempo médio e exportar seguem o motor de relatórios
	expect(t, ad.do("GET", "/v1/relatorios/crm-funil"+q+"&sort=tempo_dias&order=desc", nil), 200)
}

// Etapa pulada conta como alcançada (a oportunidade chegou além dela) e nenhuma porcentagem passa de 100.
func TestCRMFunilEtapaPuladaEHistoricoEIsolamento(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM G09 Pulo")
	ad := c.x.admin
	expect(t, ad.do("POST", "/v1/crm-campo/oportunidade-etapas", map[string]any{"nome": "Contrato", "ordem": 5}), 201)
	nova := func(titulo string) string {
		r := ad.do("POST", "/v1/crm-campo/oportunidades", map[string]any{"titulo": titulo, "cliente_id": c.clientes[0], "valor": "100"})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	pulou := nova("Pulou a negociação")
	nova("Ficou na proposta")
	expect(t, ad.do("POST", "/v1/crm-campo/oportunidades/"+pulou+"/mover", map[string]any{"etapa_id": etapaDe(t, ad, "Contrato")}), 200)
	linhas, _ := relMapas(t, ad, "/v1/relatorios/crm-funil?de="+diaMais(-1)+"&ate="+diaMais(0)+"&colunas=ordem,etapa,entraram,pct_total,pct_anterior")
	esperado := [][4]string{{"Proposta", "2", "100.0", ""}, {"Negociação", "1", "50.0", "50.0"}, {"Contrato", "1", "50.0", "100.0"}}
	if len(linhas) < 3 {
		t.Fatalf("etapas: %v", linhas)
	}
	for i, e := range esperado {
		l := linhas[i]
		if l["etapa"] != e[0] || l["entraram"] != e[1] || l["pct_total"] != e[2] || l["pct_anterior"] != e[3] {
			t.Fatalf("etapa %d: %v esperado %v", i, l, e)
		}
	}
	// o histórico guarda uma passagem aberta por oportunidade e fecha a anterior a cada movimento
	var abertas, passagens int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE saiu_em IS NULL), count(*) FROM crm_oport_historico WHERE oportunidade_id = $1`, pulou).Scan(&abertas, &passagens); err != nil || abertas != 1 || passagens != 2 {
		t.Fatalf("histórico: abertas %d passagens %d %v", abertas, passagens, err)
	}
	// etapa com histórico não se apaga
	expect(t, ad.do("DELETE", "/v1/crm-campo/oportunidade-etapas/"+etapaDe(t, ad, "Negociação"), nil), 204)
	expect(t, ad.do("DELETE", "/v1/crm-campo/oportunidade-etapas/"+etapaDe(t, ad, "Proposta"), nil), 422)

	// isolamento da tabela nova
	outra := novoCenarioRotas(t, h, "CRM G09 Pulo Outra")
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM crm_oport_historico`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("crm_oport_historico sem empresa: %d %v", n, err)
	}
	if linhas, _ = relMapas(t, outra.x.admin, "/v1/relatorios/crm-funil?de="+diaMais(-1)+"&ate="+diaMais(0)+"&colunas=etapa,entraram"); linhas[0]["entraram"] != "0" {
		t.Fatalf("a outra empresa viu o histórico: %v", linhas)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO crm_oport_historico(tenant_id, oportunidade_id, etapa_id)
		SELECT t.id, h.oportunidade_id, h.etapa_id FROM crm_oport_historico h, tenants t WHERE t.id <> h.tenant_id LIMIT 1`); err == nil {
		t.Fatal("uma passagem cruzou empresas")
	}
}

func TestCRMFunilGanhosPerdasEPeriodoAnterior(t *testing.T) {
	h := setup(t)
	f := novoCenarioFunil(t, h, "CRM G09 Perdas")
	ad := f.x.admin
	// últimos 5 dias: ganha A1 (há 2 dias) e perdida B1 (agora); o período anterior (de -9 a -5 dias) tem a A2, perdida há 7 dias
	q := "?de=" + diaMais(-4) + "&ate=" + diaMais(0) + "&colunas=resultado,motivo,qtd,valor,pct"
	linhas, _ := relMapas(t, ad, "/v1/relatorios/crm-ganhos-perdas"+q)
	if len(linhas) != 2 { // só A1 (ganha há 2 dias) e B1 (perdida agora): a A2 foi perdida há 7 dias e cai no período anterior
		t.Fatalf("linhas: %v", linhas)
	}
	var ganha, conc map[string]string
	for _, l := range linhas {
		switch {
		case l["resultado"] == "ganha":
			ganha = l
		case l["motivo"] == "Fechou com concorrente":
			conc = l
		}
	}
	if ganha == nil || conc == nil || ganha["qtd"] != "1" || conc["qtd"] != "1" || conc["pct"] != "100.0" {
		t.Fatalf("linhas: %v", linhas)
	}
	// as perdas somadas no período largo trazem os dois motivos
	linhas, _ = relMapas(t, ad, "/v1/relatorios/crm-ganhos-perdas?de="+diaMais(-30)+"&ate="+diaMais(0)+"&colunas=resultado,motivo,qtd,valor,pct")
	motivos := map[string]string{}
	for _, l := range linhas {
		if l["resultado"] == "perdida" {
			motivos[l["motivo"]] = l["qtd"] + "/" + l["pct"]
		}
	}
	if len(motivos) != 2 || motivos["Preço alto"] != "1/50.0" || motivos["Fechou com concorrente"] != "1/50.0" {
		t.Fatalf("motivos: %v", motivos)
	}
	// o período curto compara com o anterior de mesma duração
	_, r := relMapas(t, ad, "/v1/relatorios/crm-ganhos-perdas"+q)
	if g := cartaoDe(t, r, "Ganhas"); g["valor"] != "1" || !strings.Contains(g["detalhe"].(string), "anterior: 0") {
		t.Fatalf("ganhas: %v", g)
	}
	if p := cartaoDe(t, r, "Perdidas"); p["valor"] != "2" && p["valor"] != "1" || !strings.Contains(p["detalhe"].(string), "anterior: 1") {
		t.Fatalf("perdidas: %v", p)
	}
	if tx := cartaoDe(t, r, "Taxa de ganho"); tx["valor"] != "50.0%" || !strings.Contains(tx["detalhe"].(string), "anterior: 0.0%") {
		t.Fatalf("taxa: %v", tx)
	}
}

func TestCRMFunilPipelineEscopoELojas(t *testing.T) {
	h := setup(t)
	f := novoCenarioFunil(t, h, "CRM G09 Pipeline")
	ad := f.x.admin
	cols := "&colunas=grupo,qtd,valor,ponderado,atrasadas"
	// por etapa: A3 (proposta, 500, 30%, com ação vencida) e B2 (negociação, 300, 60%)
	linhas, r := relMapas(t, ad, "/v1/relatorios/crm-pipeline?agrupar=etapa"+cols)
	if len(linhas) != 2 || linhas[0]["grupo"] != "Proposta" || linhas[1]["grupo"] != "Negociação" {
		t.Fatalf("por etapa: %v", linhas)
	}
	if l := linhas[0]; l["qtd"] != "1" || l["valor"] != "500" && l["valor"] != "500.00" || l["ponderado"] != "150" && l["ponderado"] != "150.00" || l["atrasadas"] != "1" {
		t.Fatalf("proposta: %v", l)
	}
	if l := linhas[1]; l["ponderado"] != "180" && l["ponderado"] != "180.00" || l["atrasadas"] != "0" {
		t.Fatalf("negociação: %v", l)
	}
	if cartaoDe(t, r, "Valor em aberto")["valor"] != "800.00" || cartaoDe(t, r, "Valor ponderado")["valor"] != "330.00" || cartaoDe(t, r, "Em aberto")["valor"] != "2" {
		t.Fatalf("cartões: %v", r.Cartoes)
	}
	// por vendedor, e o filtro de vendedor
	linhas, _ = relMapas(t, ad, "/v1/relatorios/crm-pipeline?agrupar=vendedor"+cols+"&sort=valor&order=desc")
	if len(linhas) != 2 || !strings.Contains(linhas[0]["grupo"], "Vendedor Funil") || linhas[0]["qtd"] != "1" {
		t.Fatalf("por vendedor: %v", linhas)
	}
	if linhas, _ = relMapas(t, ad, "/v1/relatorios/crm-pipeline?agrupar=vendedor&vendedor_id="+f.vend2ID+cols); len(linhas) != 1 || linhas[0]["valor"] != "300" && linhas[0]["valor"] != "300.00" {
		t.Fatalf("filtro de vendedor: %v", linhas)
	}
	// o filtro de loja segue as lojas do vendedor da oportunidade
	if linhas, _ = relMapas(t, ad, "/v1/relatorios/crm-pipeline?loja_id="+f.x.lojaA+cols); len(linhas) != 1 || linhas[0]["grupo"] != "Proposta" {
		t.Fatalf("loja A: %v", linhas)
	}
	if linhas, _ = relMapas(t, ad, "/v1/relatorios/crm-pipeline?loja_id="+f.x.lojaB+cols); len(linhas) != 1 || linhas[0]["grupo"] != "Negociação" {
		t.Fatalf("loja B: %v", linhas)
	}
	// o vendedor comum só vê a própria carteira, mesmo pedindo outro vendedor; o funil e as perdas também
	linhas, _ = relMapas(t, f.vend, "/v1/relatorios/crm-pipeline?agrupar=vendedor&vendedor_id="+f.vend2ID+cols)
	if len(linhas) != 1 || linhas[0]["valor"] != "500" && linhas[0]["valor"] != "500.00" {
		t.Fatalf("vendedor A pediu o B: %v", linhas)
	}
	_, r = relMapas(t, f.vend, "/v1/relatorios/crm-funil?de="+diaMais(-30)+"&ate="+diaMais(0))
	if cartaoDe(t, r, "Criadas")["valor"] != "3" || cartaoDe(t, r, "Perdidas")["valor"] != "1" {
		t.Fatalf("funil do vendedor A: %v", r.Cartoes)
	}
	linhas, _ = relMapas(t, f.vend2, "/v1/relatorios/crm-ganhos-perdas?de="+diaMais(-30)+"&ate="+diaMais(0)+"&colunas=resultado,motivo,qtd")
	if len(linhas) != 1 || linhas[0]["motivo"] != "Fechou com concorrente" {
		t.Fatalf("perdas do vendedor B: %v", linhas)
	}
	// sem acesso ao CRM de campo, ou sem relatórios de vendas, o relatório não abre nem aparece no catálogo
	semCRM, _ := funcionarioComAcesso(t, h, ad, "So Relatorio", []string{"relatorios.vendas.ver"}, []string{f.x.lojaA})
	semRel, _ := funcionarioComAcesso(t, h, ad, "So Rotas", []string{"rotas.ver"}, []string{f.x.lojaA})
	for _, id := range []string{"crm-funil", "crm-ganhos-perdas", "crm-pipeline"} {
		expect(t, semCRM.do("GET", "/v1/relatorios/"+id, nil), 403)
		expect(t, semRel.do("GET", "/v1/relatorios/"+id, nil), 403)
		if !idEm(idsCatalogo(t, f.vend), id) || idEm(idsCatalogo(t, semCRM), id) || idEm(idsCatalogo(t, semRel), id) {
			t.Fatalf("catálogo de %s", id)
		}
	}
	// outra empresa não enxerga nada
	o := novoCenarioFunil(t, h, "CRM G09 Outra")
	linhas, _ = relMapas(t, o.x.admin, "/v1/relatorios/crm-pipeline?agrupar=vendedor"+cols)
	if len(linhas) != 2 {
		t.Fatalf("a outra empresa deveria ver só as dela: %v", linhas)
	}
	for _, l := range linhas {
		if l["valor"] == "" {
			t.Fatalf("linha vazia: %v", l)
		}
	}
	// o vendedor de outra empresa nem existe para esta: o filtro recusa o id (422) em vez de devolver uma lista vazia
	expect(t, o.x.admin.do("GET", "/v1/relatorios/crm-pipeline?agrupar=vendedor&vendedor_id="+f.vendID+cols, nil), 422)
}

func idEm(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

func TestCRMFunilPainelEMCP(t *testing.T) {
	h := setup(t)
	f := novoCenarioFunil(t, h, "CRM G09 Painel")
	ad := f.x.admin
	corpo := func() map[string]any {
		return map[string]any{"de": diaMais(-30), "ate": diaMais(0), "widgets": []any{widget("pipe", "crm_pipeline"), widget("pipev", "crm_pipeline", "agrupar", "vendedor"), widget("funil", "crm_funil", "comparar", "anterior"), widget("perdas", "crm_perdas")}}
	}
	res := painelDados(t, ad, corpo())
	itens := func(r painelRes) []map[string]any {
		if r.Status != "ok" {
			t.Fatalf("widget %s: %s", r.Status, r.Mensagem)
		}
		var out []map[string]any
		for _, i := range r.Dados["itens"].([]any) {
			out = append(out, i.(map[string]any))
		}
		return out
	}
	p := itens(res["pipe"])
	if len(p) != 2 || p[0]["rotulo"] != "Proposta" || p[0]["valor"] != "500.00" || p[1]["valor"] != "300.00" || res["pipe"].Dados["total"] != "800.00" {
		t.Fatalf("pipeline: %v", res["pipe"].Dados)
	}
	if pv := itens(res["pipev"]); len(pv) != 2 {
		t.Fatalf("pipeline por vendedor: %v", pv)
	}
	fu := itens(res["funil"])
	if len(fu) != 3 || fu[0]["rotulo"] != "Proposta" || fu[0]["valor"] != "5" || fu[1]["valor"] != "3" || fu[2]["valor"] != "1" || fu[0]["anterior"] != "0" {
		t.Fatalf("funil: %v", res["funil"].Dados)
	}
	pe := itens(res["perdas"])
	if len(pe) != 2 || res["perdas"].Dados["total"] != "2" {
		t.Fatalf("perdas: %v", res["perdas"].Dados)
	}
	// o vendedor comum vê só os números dele; sem o acesso ao CRM o widget não é liberado
	rv := painelDados(t, f.vend, corpo())
	if p := itens(rv["pipe"]); len(p) != 1 || p[0]["valor"] != "500.00" {
		t.Fatalf("pipeline do vendedor: %v", rv["pipe"].Dados)
	}
	semCRM, _ := funcionarioComAcesso(t, h, ad, "Painel Sem CRM", []string{"relatorios.vendas.ver"}, []string{f.x.lojaA})
	if r := painelDados(t, semCRM, corpo())["pipe"]; r.Status != "proibido" {
		t.Fatalf("sem CRM: %v", r)
	}

	// MCP: o mesmo relatório, pelo catálogo
	s := h.sessaoMCPNome(t, ad, "Agente funil CRM")
	for id, quer := range map[string]string{"crm-pipeline": "Negociação", "crm-funil": "Proposta", "crm-ganhos-perdas": "Fechou com concorrente"} {
		m, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": id}})
		if err != nil || m.IsError || !strings.Contains(textoMCP(m), quer) {
			t.Fatalf("gerar_relatorio %s: %v %s", id, err, textoMCP(m))
		}
	}
	_ = fmt.Sprint
}
