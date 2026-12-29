package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CON-07: exportação nos layouts do Domínio e da Alterdata, com o de-para (CT-06) e a configuração de códigos do contador.
func TestContabilidadeLayoutsDominioAlterdata(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Contab Layouts A")
	x := montarFiscal(t, c)
	tenant := ctTenant(t, h, "Contab Layouts A")
	ym, _ := mesCT()
	semearSPED(t, h, tenant, x.b.loja, ym, "10063021")
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lojas SET cnpj = '11.222.333/0001-81' WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Layouts", emailContador("layouts"), todosEscopos), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)

	// sem de-para: bloqueia, com as contas na pendência, e não há arquivo para baixar
	r := ce.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "dominio"})
	expect(t, r, 200)
	if r.M()["gerado"] != false || r.M()["bloqueantes"].(float64) < 1 || !strings.Contains(string(r.Body), "conta_sem_depara") {
		t.Fatalf("sem de-para devia bloquear: %s", r.Body)
	}
	expect(t, ce.do("GET", "/v1/contador/arquivos/"+r.M()["id"].(string)+"/arquivo", nil), 409)

	// de-para com classificação (não numérica): pede o código reduzido
	expect(t, ce.do("PUT", "/v1/contador/depara", map[string]any{"apoio": []map[string]any{
		{"chave": "clientes", "cod_cta": "1.1.02"}, {"chave": "receita_vendas", "cod_cta": "3.1.01"}, {"chave": "compras_estoque", "cod_cta": "1.1.05"}, {"chave": "fornecedores", "cod_cta": "2.1.01"}}}), 200)
	r = ce.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "alterdata"})
	expect(t, r, 200)
	if r.M()["gerado"] != false || !strings.Contains(string(r.Body), "conta_sem_reduzido") {
		t.Fatalf("classificação sem reduzido devia bloquear: %s", r.Body)
	}

	// configuração: códigos reduzidos, histórico padrão e usuário
	var cfg struct {
		Config map[string]any `json:"config"`
		Opcoes struct {
			Lojas  []map[string]any `json:"lojas"`
			Contas []map[string]any `json:"contas"`
		} `json:"opcoes"`
	}
	ce.do("GET", "/v1/contador/exportacoes/config", nil).JSON(&cfg)
	if len(cfg.Opcoes.Contas) != 4 || len(cfg.Opcoes.Lojas) < 1 {
		t.Fatalf("opções: %+v", cfg.Opcoes)
	}
	corpo := map[string]any{
		"usuario":    "CONTADOR",
		"historicos": map[string]any{"pagar": 1, "receber": 2, "nota_saida": 5, "nota_entrada": 6},
		"filiais":    map[string]any{},
		"centros":    map[string]any{},
		"reduzidos":  map[string]any{"1.1.02": "12", "3.1.01": "31", "1.1.05": "15", "2.1.01": "21"},
	}
	// validações: reduzido não numérico e loja de outra empresa
	bad := map[string]any{"usuario": "x|y", "historicos": corpo["historicos"], "filiais": map[string]any{}, "centros": map[string]any{}, "reduzidos": map[string]any{"1.1.02": "12a"}}
	expect(t, ce.do("PUT", "/v1/contador/exportacoes/config", bad), 422)
	outra, _ := h.empresa("Contab Layouts B")
	var lojaB string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1 LIMIT 1`, ctTenant(t, h, "Contab Layouts B")).Scan(&lojaB); err != nil {
		t.Fatal(err)
	}
	_ = outra
	expect(t, ce.do("PUT", "/v1/contador/exportacoes/config", map[string]any{"usuario": "", "historicos": corpo["historicos"], "filiais": map[string]any{lojaB: 1}, "centros": map[string]any{}, "reduzidos": map[string]any{}}), 422)
	expect(t, ce.do("PUT", "/v1/contador/exportacoes/config", map[string]any{"usuario": "", "historicos": corpo["historicos"], "filiais": map[string]any{}, "centros": map[string]any{}, "reduzidos": map[string]any{}}), 200)
	expect(t, ce.do("PUT", "/v1/contador/exportacoes/config", corpo), 200)

	// Domínio: |0000|cnpj| e, por lançamento, 6000 e 6100; Windows-1252 com CRLF; débito = crédito
	r = ce.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "dominio"})
	expect(t, r, 200)
	g := r.M()
	if g["gerado"] != true || g["tipo"] != "exportacao_dominio" || !strings.Contains(g["nome_arquivo"].(string), "11222333000181") {
		t.Fatalf("Domínio: %s", r.Body)
	}
	res := g["resumo"].(map[string]any)
	if res["lancamentos"].(float64) != 2 || res["total_debitos"] != res["total_creditos"] || res["total_debitos"] != "300.00" {
		t.Fatalf("resumo: %v", res)
	}
	arq := ce.do("GET", "/v1/contador/arquivos/"+g["id"].(string)+"/arquivo", nil)
	expect(t, arq, 200)
	txt := string(arq.Body)
	if !strings.HasPrefix(txt, "|0000|11222333000181|\r\n") || strings.Count(txt, "|6000|X||||\r\n") != 2 || strings.Count(txt, "\r\n") != strings.Count(txt, "\n") {
		t.Fatalf("Domínio:\n%q", txt)
	}
	// compra de 100 entra pelo estoque (15) e fornecedor (21); venda de 200, clientes (12) e receita (31)
	if !strings.Contains(txt, "|12|31|200,00|5|") || !strings.Contains(txt, "|15|21|100,00|6|") || !strings.Contains(txt, "|CONTADOR||") {
		t.Errorf("6100:\n%q", txt)
	}

	// Alterdata: uma linha por lançamento, tudo entre aspas, 10 colunas
	r = ce.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "alterdata"})
	expect(t, r, 200)
	if r.M()["gerado"] != true || r.M()["tipo"] != "exportacao_alterdata" {
		t.Fatalf("Alterdata: %s", r.Body)
	}
	arq = ce.do("GET", "/v1/contador/arquivos/"+r.M()["id"].(string)+"/arquivo", nil)
	linhas := strings.Split(strings.TrimSuffix(string(arq.Body), "\r\n"), "\r\n")
	if len(linhas) != 2 || !strings.HasPrefix(linhas[0], `"","`) || strings.Count(linhas[0], `","`) != 9 {
		t.Fatalf("Alterdata:\n%q", arq.Body)
	}

	// mapeamento do plano de contas
	r = ce.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "mapeamento"})
	expect(t, r, 200)
	arq = ce.do("GET", "/v1/contador/arquivos/"+r.M()["id"].(string)+"/arquivo", nil)
	// o mesmo CSV do de-para (montarCSVDePara), com a coluna codigo_reduzido no fim
	if !strings.Contains(string(arq.Body), "origem;codigo_erp;nome_erp;cod_cta;nome_cta;codigo_reduzido\n") || !strings.Contains(string(arq.Body), "apoio;clientes;Clientes (a receber);1.1.02;;12\n") {
		t.Errorf("mapeamento:\n%s", arq.Body)
	}

	// filtros: período e loja
	expect(t, ce.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "dominio", "inicio": "2020-01-01"}), 422)
	r = ce.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "dominio", "inicio": ym + "-25"})
	expect(t, r, 200)
	if r.M()["gerado"] != false || !strings.Contains(string(r.Body), "sem_lancamentos") {
		t.Fatalf("período sem lançamentos: %s", r.Body)
	}
	r = ce.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "dominio", "loja_id": x.b.loja, "inicio": ym + "-01", "fim": ym + "-28"})
	expect(t, r, 200)
	if r.M()["gerado"] != true || r.M()["loja_id"] != x.b.loja {
		t.Fatalf("loja: %s", r.Body)
	}
	r = ce.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "dominio", "loja_id": lojaB})
	expect(t, r, 200)
	if r.M()["gerado"] != false {
		t.Fatalf("loja de outra empresa não tem lançamento: %s", r.Body)
	}
	expect(t, ce.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "outro"}), 422)

	// duas lojas com filial: o contador limitado a uma delas não vê nem apaga a filial da outra (L1)
	l2 := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Layouts"})
	expect(t, l2, 201)
	corpo["filiais"] = map[string]any{x.b.loja: 1, l2.M()["id"].(string): 2}
	expect(t, ce.do("PUT", "/v1/contador/exportacoes/config", corpo), 200)

	// só um contador por empresa: troca os escopos do mesmo vínculo. Só leitura: não gera nem mexe na configuração
	escopos := func(l ...string) {
		t.Helper()
		expect(t, c.do("PATCH", "/v1/contabilidade/vinculo/escopos", map[string]any{"escopos": l}), 200)
	}
	escopos("contab.notas.ver", "contab.financeiro.ver")
	expect(t, ce.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "dominio"}), 403)
	expect(t, ce.do("PUT", "/v1/contador/exportacoes/config", corpo), 403)
	// sem o financeiro, não vê a configuração
	escopos("contab.arquivos.gerar", "contab.notas.ver")
	expect(t, ce.do("GET", "/v1/contador/exportacoes/config", nil), 403)

	// vínculo limitado a uma loja: loja de fora é recusada
	expect(t, c.do("POST", "/v1/contabilidade/vinculo/revogar", map[string]any{}), 200)
	restrito, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Restrito", emailContador("restrl"), map[string]any{"escopos": todosEscopos["escopos"], "lojas": []string{x.b.loja}}), senhaContador, true)
	cr := abrirEmpresa(t, restrito, tenant)
	expect(t, cr.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "dominio", "loja_id": l2.M()["id"]}), 403)
	expect(t, cr.do("POST", "/v1/contador/exportacoes/layout", map[string]any{"competencia": ym, "layout": "dominio", "loja_id": x.b.loja}), 200)

	var cr2 struct {
		Config struct{ Filiais map[string]int }
	}
	cr.do("GET", "/v1/contador/exportacoes/config", nil).JSON(&cr2)
	if len(cr2.Config.Filiais) != 1 || cr2.Config.Filiais[x.b.loja] != 1 {
		t.Fatalf("o contador limitado só vê a filial da loja dele: %v", cr2.Config.Filiais)
	}
	salvo := map[string]any{"usuario": "CONTADOR", "historicos": corpo["historicos"], "filiais": map[string]any{x.b.loja: 7}, "centros": map[string]any{}, "reduzidos": corpo["reduzidos"]}
	expect(t, cr.do("PUT", "/v1/contador/exportacoes/config", salvo), 200)
	var filiaisBanco string
	if err := h.db.Sys.QueryRow(ctx, `SELECT filiais::text FROM contab_layout_config WHERE tenant_id = $1`, tenant).Scan(&filiaisBanco); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(filiaisBanco, l2.M()["id"].(string)+`": 2`) || !strings.Contains(filiaisBanco, x.b.loja+`": 7`) {
		t.Fatalf("a filial da loja escondida devia ficar e a da visível mudar: %s", filiaisBanco)
	}

	// isolamento: a empresa B não vê a configuração de A, e o papel da aplicação sem empresa não lê a tabela
	b, _ := h.empresa("Contab Layouts C")
	ctB, _, _ := aceitarConvite(t, h, ctConvite(t, h, b, "Contador LC", emailContador("layoutsc"), todosEscopos), senhaContador, true)
	cb := abrirEmpresa(t, ctB, ctTenant(t, h, "Contab Layouts C"))
	var cfgB struct{ Config struct{ Usuario string } }
	cb.do("GET", "/v1/contador/exportacoes/config", nil).JSON(&cfgB)
	if cfgB.Config.Usuario != "" {
		t.Fatalf("C vê a configuração de A: %+v", cfgB)
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM contab_layout_config`).Scan(&n); err != nil || n != 0 {
		t.Errorf("contab_layout_config sem empresa: %d %v", n, err)
	}
	if _, err := h.api.Sys.Exec(ctx, `SELECT count(*) FROM contab_layout_config`); err == nil {
		t.Error("nitrous_sys não deveria ler contab_layout_config")
	}

	// MCP: mesmo service
	// mcp-sessao:ok o token é o do portal do contador (nct_), não uma chave de agente
	s, err := mcpSession(t, h, cr.token)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rm, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "contador_gerar_exportacao_layout", Arguments: map[string]any{"competencia": ym, "layout": "alterdata"}})
	if rm.IsError || !strings.Contains(rm.Content[0].(*mcp.TextContent).Text, "exportacao_alterdata") {
		t.Fatalf("MCP: %v", rm.Content)
	}
}
