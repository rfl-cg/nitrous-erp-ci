package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FIS-03: camada «Obrigações» da Agenda, o cartão do Painel e a ferramenta MCP, todos pelo mesmo calendário (fiscal/calendario).

func (c cenarioFiscalAg) regime(t *testing.T, h *harness, loja string, crt int) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO fiscal_lojas (tenant_id, loja_id, crt, uf) VALUES ($1, $2, $3, 'BA')
		ON CONFLICT (loja_id) DO UPDATE SET crt = EXCLUDED.crt, uf = 'BA'`, c.tenant, loja, crt); err != nil {
		t.Fatal(err)
	}
}

func (v visaoAg) titulosDe(loja string) []string {
	var out []string
	for _, it := range v.Itens {
		if it.Tipo == "obrigacao_fiscal" && strings.Contains(it.Subtitulo, loja) {
			out = append(out, it.Titulo+"|"+it.Dia)
		}
	}
	return out
}

func TestAgendaCamadaObrigacoes(t *testing.T) {
	h := setup(t)
	c := novoCenarioFiscalAg(t, h, "Agenda Obrigacoes")
	c.regime(t, h, c.x.lojaA, 1) // Simples
	c.regime(t, h, c.x.lojaB, 3) // regime normal
	q := "de=2026-12-01&ate=2026-12-31&camadas=obrigacoes"

	v := agendaDe(t, c.x.admin, q)
	if v.estado("obrigacoes") != "ok" {
		t.Fatalf("estado: %s", v.estado("obrigacoes"))
	}
	var das, pis, irpj int
	for _, it := range v.Itens {
		if it.Camada != "obrigacoes" || !it.SomenteLeitura {
			t.Fatalf("item deve ser da camada e somente leitura: %+v", it)
		}
		switch {
		case strings.HasPrefix(it.Titulo, "DAS"):
			das++
			// 20/12/2026 é domingo: o DAS prorroga para segunda, 21/12 (regra gravada).
			if it.Dia != "2026-12-21" || !strings.Contains(it.Subtitulo, "não é dia útil") {
				t.Fatalf("DAS: %+v", it)
			}
		case strings.HasPrefix(it.Titulo, "PIS"):
			pis++
			if it.Dia != "2026-12-24" { // 25/12 é Natal: antecipa
				t.Fatalf("PIS/Cofins: %+v", it)
			}
		case strings.HasPrefix(it.Titulo, "IRPJ"):
			irpj++
		}
	}
	// A loja A (Simples) tem só o DAS; a B (normal) tem PIS/Cofins e IRPJ; a C não tem dados fiscais.
	if das != 1 || pis != 1 || irpj != 1 {
		t.Fatalf("das=%d pis=%d irpj=%d: %+v", das, pis, irpj, v.Itens)
	}
	var nomeA string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT nome FROM lojas WHERE id = $1`, c.x.lojaA).Scan(&nomeA); err != nil {
		t.Fatal(err)
	}
	if ts := v.titulosDe(nomeA + " · "); len(ts) != 1 || !strings.HasPrefix(ts[0], "DAS") {
		t.Fatalf("a loja do Simples deve ver só o DAS: %v", ts)
	}

	// Quem só tem a loja A não vê a loja B (PIS/Cofins e IRPJ ficam de fora).
	soA := usuarioComLojas(t, h, c.x.admin, "Obrig Loja A", []string{"agenda.ver", "fiscal.notas.ver"}, []string{c.x.lojaA})
	v = agendaDe(t, soA, q)
	if n, _, _ := v.tipo("obrigacao_fiscal"); n != 1 {
		t.Fatalf("escopo de lojas: %d itens: %+v", n, v.Itens)
	}
	// Sem permissão fiscal a camada fica trancada.
	sem := usuarioComLojas(t, h, c.x.admin, "Obrig Sem Fiscal", []string{"agenda.ver"}, []string{c.x.lojaA, c.x.lojaB})
	v = agendaDe(t, sem, q)
	if v.estado("obrigacoes") != "trancada" {
		t.Fatalf("camada sem permissão: %s", v.estado("obrigacoes"))
	}
	if n, _, _ := v.tipo("obrigacao_fiscal"); n != 0 {
		t.Fatalf("camada trancada vazou: %d", n)
	}
	// Camada desligada nas preferências: nada volta.
	expect(t, c.x.admin.do("PUT", "/v1/agenda/preferencias", map[string]any{"camadas_ocultas": []string{"obrigacoes"}, "visao_padrao": "mes", "lembrete_min": 15, "lembrete_email": false}), 200)
	if n, _, _ := agendaDe(t, c.x.admin, "de=2026-12-01&ate=2026-12-31").tipo("obrigacao_fiscal"); n != 0 {
		t.Fatalf("camada desligada devolveu %d itens", n)
	}
	// Outra empresa não vê nada (RLS).
	outra, _ := h.empresa("Agenda Obrigacoes Outra")
	// (a outra empresa tem a própria loja, com os dados fiscais padrão; só não pode ver as lojas desta.)
	vo := agendaDe(t, outra, q)
	if len(vo.titulosDe(nomeA+" · ")) != 0 || len(vo.titulosDe("Filial B · ")) != 0 {
		t.Fatalf("outra empresa viu lojas desta: %+v", vo.Itens)
	}
}

func TestMCPListarObrigacoesFiscais(t *testing.T) {
	h := setup(t)
	c := novoCenarioFiscalAg(t, h, "Obrigacoes MCP")
	c.regime(t, h, c.x.lojaA, 1)
	c.regime(t, h, c.x.lojaB, 3)
	s := h.sessaoMCP(t, c.x.admin)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_obrigacoes_fiscais", Arguments: map[string]any{"de": "2026-12-01", "ate": "2026-12-31"}})
	if err != nil {
		t.Fatal(err)
	}
	texto := textoMCP(res)
	for _, quer := range []string{"das_simples", "pis_cofins", "irpj", `"data":"2026-12-21"`, `"nominal":"2026-12-20"`, "fonte_url", "confira com a sua contabilidade"} {
		if res.IsError || !strings.Contains(texto, quer) {
			t.Fatalf("falta %q: %s", quer, texto)
		}
	}
}

func TestPainelCartaoProximasObrigacoes(t *testing.T) {
	h := setup(t)
	c := novoCenarioFiscalAg(t, h, "Painel Obrigacoes")
	c.regime(t, h, c.x.lojaA, 3)
	r := c.x.admin.do("GET", "/v1/painel/catalogo", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "obrigacoes_proximas") {
		t.Fatalf("catálogo sem o cartão: %s", r.Body)
	}
	out := painelDados(t, c.x.admin, map[string]any{"widgets": []map[string]any{widget("o1", "obrigacoes_proximas")}})
	o := out["o1"]
	if o.Status != "ok" {
		t.Fatalf("cartão: %s %s", o.Status, o.Mensagem)
	}
	itens, _ := o.Dados["itens"].([]any)
	total, _ := o.Dados["total"].(float64)
	if len(itens) == 0 || len(itens) > 6 || int(total) < len(itens) {
		t.Fatalf("cartão sem as próximas obrigações: %+v", o.Dados)
	}
	// Só o administrador da loja A tem acesso a ela; quem não vê notas nem relatórios fiscais não recebe o cartão.
	sem := usuarioComLojas(t, h, c.x.admin, "Painel Sem Fiscal", []string{"agenda.ver"}, []string{c.x.lojaA})
	out = painelDados(t, sem, map[string]any{"widgets": []map[string]any{widget("o1", "obrigacoes_proximas")}})
	if out["o1"].Status == "ok" {
		t.Fatalf("sem permissão fiscal o cartão veio: %+v", out["o1"])
	}
}

// FIS-05: fiscal_lojas.regime_lucro decide IRPJ e CSLL da loja de regime normal: Presumido só em jan, abr, jul e out; Real todo mês;
// vazio como antes (todo mês). A coluna só aceita os três valores.
func TestAgendaObrigacoesRegimeLucro(t *testing.T) {
	h := setup(t)
	c := novoCenarioFiscalAg(t, h, "Agenda Obrig Lucro")
	c.regime(t, h, c.x.lojaB, 3)
	ctx := context.Background()
	titulos := func(de, ate string) string {
		var out []string
		for _, it := range agendaDe(t, c.x.admin, "de="+de+"&ate="+ate+"&camadas=obrigacoes").Itens {
			out = append(out, strings.Fields(it.Titulo)[0])
		}
		return strings.Join(out, ",")
	}
	def := func(lucro string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `UPDATE fiscal_lojas SET regime_lucro = $2 WHERE loja_id = $1`, c.x.lojaB, lucro); err != nil {
			t.Fatal(err)
		}
	}
	// Vazio: como hoje (IRPJ e CSLL todo mês, com PIS/Cofins).
	if got := titulos("2026-02-01", "2026-02-28"); !strings.Contains(got, "IRPJ") || !strings.Contains(got, "CSLL") || !strings.Contains(got, "PIS") {
		t.Fatalf("sem regime informado, fevereiro: %s", got)
	}
	// PIS e Cofins acabam na competência de dezembro de 2026: de fevereiro de 2027 em diante a agenda não os lista.
	if got := titulos("2027-02-01", "2027-02-28"); !strings.Contains(got, "IRPJ") || strings.Contains(got, "PIS") {
		t.Fatalf("fevereiro de 2027: %s", got)
	}
	def("presumido")
	if got := titulos("2026-02-01", "2026-02-28"); strings.Contains(got, "IRPJ") || strings.Contains(got, "CSLL") || !strings.Contains(got, "PIS") {
		t.Fatalf("presumido em fevereiro: %s", got)
	}
	if got := titulos("2026-04-01", "2026-04-30"); !strings.Contains(got, "IRPJ") || !strings.Contains(got, "CSLL") {
		t.Fatalf("presumido em abril: %s", got)
	}
	def("real")
	if got := titulos("2026-02-01", "2026-02-28"); !strings.Contains(got, "IRPJ") || !strings.Contains(got, "CSLL") {
		t.Fatalf("real em fevereiro: %s", got)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE fiscal_lojas SET regime_lucro = 'outro' WHERE loja_id = $1`, c.x.lojaB); err == nil {
		t.Fatal("o CHECK deveria recusar um regime de lucro desconhecido")
	}
}

// A configuração fiscal da loja grava, devolve e limpa o regime de lucro (omitir mantém; valor desconhecido é recusado).
func TestFiscalConfigRegimeLucro(t *testing.T) {
	h := setup(t)
	c := novoCenarioFiscalAg(t, h, "Config Regime Lucro")
	lido := func() string {
		r := c.x.admin.do("GET", "/v1/fiscal/config", nil)
		expect(t, r, 200)
		s, _ := r.M()["regime_lucro"].(string)
		return s
	}
	if lido() != "" {
		t.Fatalf("padrão deveria ser vazio: %q", lido())
	}
	expect(t, c.x.admin.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "regime_lucro": "presumido"})), 200)
	if lido() != "presumido" {
		t.Fatalf("depois de gravar: %q", lido())
	}
	expect(t, c.x.admin.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200) // omitido mantém
	if lido() != "presumido" {
		t.Fatalf("omitir deveria manter: %q", lido())
	}
	expect(t, c.x.admin.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "regime_lucro": "xyz"})), 422)
	expect(t, c.x.admin.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "regime_lucro": "real"})), 422) // só no CRT 3
	expect(t, c.x.admin.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "regime_lucro": ""})), 200)     // vazio limpa
	if lido() != "" {
		t.Fatalf("vazio deveria limpar: %q", lido())
	}
}
