package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"
)

// conferirCelulasDRE: LX-14a. Para cada valor da tabela (linha x mês, total e «Fora da DRE»), a lista por trás dele soma
// exatamente o valor, também item a item. Devolve quantos valores diferentes de zero conferiu.
func conferirCelulasDRE(t *testing.T, c *client, query string) int {
	t.Helper()
	r := c.do("GET", "/v1/financeiro/dre?"+query, nil)
	expect(t, r, 200)
	dre := r.M()
	meses := dre["meses"].([]any)
	preenchidas := 0
	celula := func(alvo, quer string) {
		t.Helper()
		r := c.do("GET", "/v1/financeiro/dre/lancamentos?"+query+alvo+"&per_page=500", nil)
		expect(t, r, 200)
		x := r.M()
		soma := decimal.Zero
		for _, i := range x["items"].([]any) {
			soma = soma.Add(decimal.RequireFromString(i.(map[string]any)["valor"].(string)))
		}
		if x["soma"] != quer || soma.StringFixed(2) != quer || int(x["total"].(float64)) != len(x["items"].([]any)) {
			t.Errorf("DRE %s%s: célula %s, lista soma %v (itens %s): %v", query, alvo, quer, x["soma"], soma.StringFixed(2), x["items"])
		}
		if quer != "0.00" {
			preenchidas++
		}
	}
	colunas := func(alvo string, valores []any, total any) {
		t.Helper()
		for i, m := range meses {
			celula(alvo+"&mes="+m.(map[string]any)["chave"].(string), valores[i].(string))
		}
		celula(alvo, total.(string))
	}
	for _, x := range dre["linhas"].([]any) {
		l := x.(map[string]any)
		alvo := ""
		if l["id"] != nil {
			alvo = "&linha=" + l["id"].(string)
		} else {
			alvo = "&proprias=true&linha=" + l["grupo_id"].(string)
		}
		colunas(alvo, l["valores"].([]any), l["total"])
	}
	colunas("&fora=true", dre["fora_dre"].([]any), dre["fora_dre_total"])
	return preenchidas
}

func TestDRELancamentos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin DRE Lista")
	f := montarDRE(t, c)
	const periodo = "de=2020-03&ate=2020-04"
	for _, extra := range []string{"", "&exibir_transferencias=false", "&buscar_por=competencia", "&buscar_por=competencia&situacao=em_atraso",
		"&centro_custo_id=" + f.centro, "&categoria_id=" + f.catAdm} {
		if n := conferirCelulasDRE(t, c, periodo+extra); n == 0 {
			t.Errorf("DRE %s: nenhuma célula com valor para conferir", extra)
		}
	}

	// o que a lista diz de cada parcela: pela baixa, o rateio de P3 em Despesas administrativas
	itens := c.do("GET", "/v1/financeiro/dre/lancamentos?"+periodo+"&linha="+f.catAdm+"&mes=2020-04", nil).M()["items"].([]any)
	vistos := map[string]string{}
	for _, x := range itens {
		i := x.(map[string]any)
		vistos[i["descricao"].(string)] = i["valor"].(string) + " " + i["origem"].(string) + " " + i["componente"].(string) + " " + i["data"].(string)
		if i["lancamento_id"] == nil || i["conta_plano"] == "" || i["loja_nome"] == "" {
			t.Errorf("parcela incompleta: %v", i)
		}
	}
	if len(vistos) != 2 || vistos["P1"] != "-300.00 baixa valor 2020-04-02" || !strings.HasPrefix(vistos["P3"], "-50.00 baixa valor") {
		t.Errorf("Despesas administrativas em abril: %v", vistos)
	}

	// paginação: a soma é a da célula inteira, não a da página
	p := c.do("GET", "/v1/financeiro/dre/lancamentos?"+periodo+"&linha="+f.catAdm+"&per_page=1&page=2", nil).M()
	if p["soma"] != "-350.00" || p["total"].(float64) != 2 || len(p["items"].([]any)) != 1 {
		t.Errorf("paginação: %v", p)
	}

	// categoria inativa: o valor passa para «Fora da DRE», e a lista acompanha
	var cat map[string]any
	for _, x := range lista(t, c, "/v1/financeiro/categorias-dre") {
		if x["id"] == f.catAdm {
			cat = x
		}
	}
	var contas []string
	for _, x := range cat["contas"].([]any) {
		contas = append(contas, x.(map[string]any)["id"].(string))
	}
	expect(t, c.do("PUT", "/v1/financeiro/categorias-dre/"+f.catAdm, map[string]any{"nome": cat["nome"], "tipo": "despesa", "parent_id": cat["parent_id"], "ativo": false, "conta_ids": contas}), 200)
	conferirCelulasDRE(t, c, periodo)

	expect(t, c.do("GET", "/v1/financeiro/dre/lancamentos?"+periodo+"&linha="+f.catAdm, nil), 422) // a linha saiu da DRE
	expect(t, c.do("GET", "/v1/financeiro/dre/lancamentos?"+periodo+"&mes=2021-01", nil), 422)
	expect(t, c.do("GET", "/v1/financeiro/dre/lancamentos?"+periodo+"&linha=x", nil), 422)

	s := h.sessaoMCP(t, c)
	res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "consultar_lancamentos_dre", Arguments: map[string]any{"de": "2020-03", "ate": "2020-04", "mes": "2020-03", "buscar_por": "competencia"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"descricao":"R1"`) || strings.Contains(textoMCP(res), `"descricao":"R4"`) {
		t.Fatalf("consultar_lancamentos_dre: %s", textoMCP(res))
	}

	// mesma permissão da DRE; outra empresa não vê nada
	semRelatorios, _ := usuarioNoGrupo(t, h, c, "Sem relatórios", []string{"financeiro.pagar.ver", "financeiro.receber.ver"})
	expect(t, semRelatorios.do("GET", "/v1/financeiro/dre/lancamentos?"+periodo, nil), 403) // a permissão é a da DRE
	outra, _ := h.empresa("Fin DRE Lista B")
	if x := outra.do("GET", "/v1/financeiro/dre/lancamentos?"+periodo, nil).M(); x["total"].(float64) != 0 || x["soma"] != "0.00" {
		t.Errorf("a outra empresa viu lançamentos: %v", x)
	}
}

// Quem só vê a própria carteira em Contas a receber (PERM-05) recebe o valor do resto, sem dizer de quem é.
func TestDRELancamentosEscopo(t *testing.T) {
	x := novoEscopoCenarioCom(t, "DRE Escopo", []string{"financeiro.relatorios.ver", "financeiro.receber.ver"})
	x.ligar(t, "ativo", x.uA, "proprio")
	const periodo = "de=2026-11&ate=2026-11&buscar_por=competencia"
	r := x.a.do("GET", "/v1/financeiro/dre/lancamentos?"+periodo+"&per_page=500", nil)
	expect(t, r, 200)
	corpo := string(r.Body)
	if strings.Contains(corpo, x.lancB) || strings.Contains(corpo, marcaEscopoB) || !strings.Contains(corpo, x.lancA) || !strings.Contains(corpo, "Fora do seu alcance") {
		t.Fatalf("escopo na lista da DRE: %s", corpo)
	}
	adm := x.admin.do("GET", "/v1/financeiro/dre/lancamentos?"+periodo+"&per_page=500", nil).M()
	visto := r.M()
	soma, ocultas := decimal.Zero, 0
	for _, i := range visto["items"].([]any) {
		p := i.(map[string]any)
		soma = soma.Add(decimal.RequireFromString(p["valor"].(string)))
		if p["origem"] == "oculto" {
			ocultas++
			if p["data"] != "" || p["loja_nome"] != "" || p["conta_plano"] != "" || p["lancamento_id"] != nil {
				t.Errorf("a linha do que está fora do alcance diz demais: %v", p)
			}
		}
	}
	// o que está fora do alcance vem numa linha só; a soma continua a da DRE
	if visto["soma"] != adm["soma"] || soma.StringFixed(2) != adm["soma"] || ocultas != 1 || int(visto["total"].(float64)) != len(visto["items"].([]any)) {
		t.Errorf("soma e linha única: %v (itens %s, ocultas %d), admin %v", visto["soma"], soma.StringFixed(2), ocultas, adm["soma"])
	}
}
