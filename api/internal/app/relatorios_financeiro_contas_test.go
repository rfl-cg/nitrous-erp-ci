package app_test

import (
	"context"
	"encoding/json"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"reflect"
	"strings"
	"testing"
)

func TestRelatoriosR10Contas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R10")
	c := x.admin
	b := montarFin(t, c)
	// Usa duas contas existentes para conferir a classificação numérica 1.1.2 < 1.1.10.
	for _, pc := range lista(t, c, "/v1/financeiro/plano-contas") {
		if pc["codigo"] == "1.1.10" {
			b.despesa = pc["id"].(string)
		}
	}

	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "100,00", "juros": "10,00", "desconto": "5,00", "centro_custo_id": b.centro}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/baixas", map[string]any{"valor": "20,00", "data": "2026-12-10"}), 200)
	// Rateio 60/40: 105 no total; baixa 20 + aberto 85, distribuídos em 63 e 42.
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO lancamento_rateios(tenant_id,lancamento_id,ordem,plano_conta_id,centro_custo_id,percentual,valor) SELECT tenant_id,id,1,$2::uuid,$3::uuid,60,60 FROM lancamentos WHERE id=$1 UNION ALL SELECT tenant_id,id,2,$4::uuid,NULL,40,40 FROM lancamentos WHERE id=$1`, id, b.despesa, b.centro, b.despesa2)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "200,00"})), 201)
	q := "?de=2026-12-01&ate=2026-12-31&loja_id=" + x.lojaA
	p := gerarRel(t, c, "/v1/relatorios/plano-de-contas"+q)
	if valorCartao(t, p, "Receitas") != "200.00" || valorCartao(t, p, "Despesas") != "-105.00" || valorCartao(t, p, "Saldo líquido") != "95.00" {
		t.Fatalf("totais: %+v", p.Cartoes)
	}
	var folhas []string
	for _, l := range p.mapas() {
		if l["classificacao"] == "1.1.2" || l["classificacao"] == "1.1.10" {
			folhas = append(folhas, l["classificacao"])
		}
		if l["classificacao"] == "1.1.10" && !strings.HasPrefix(l["valor"], "-63.") {
			t.Fatalf("rateio: %+v", l)
		}
	}
	if strings.Join(folhas, ",") != "1.1.2,1.1.10" {
		t.Fatalf("ordem: %v", folhas)
	}

	centro := gerarRel(t, c, "/v1/relatorios/centros-de-custo"+q)
	if centro.Total != 1 || !strings.HasPrefix(centro.mapas()[0]["valor"], "-63.") {
		t.Fatalf("centro: %+v", centro.mapas())
	}
	filtro := gerarRel(t, c, "/v1/relatorios/plano-de-contas"+q+"&centro_custo_id="+b.centro)
	if valorCartao(t, filtro, "Despesas") != "-63.00" {
		t.Fatal(filtro.Cartoes)
	}
	expect(t, c.do("POST", "/v1/financeiro/transferencias", map[string]any{"conta_origem_id": b.conta2, "conta_destino_id": b.conta, "valor": "50,00", "forma_pagamento_id": b.din, "vencimento": "2026-12-10"}), 201)
	banco := gerarRel(t, c, "/v1/relatorios/contas-bancarias?ate=2026-12-31&conta_bancaria_id="+b.conta2)
	if banco.Total != 1 || banco.mapas()[0]["saldo"] != "950.00" {
		t.Fatalf("banco: %+v", banco.mapas())
	}
	antes := gerarRel(t, c, "/v1/relatorios/contas-bancarias?ate=2000-01-01&conta_bancaria_id="+b.conta2)
	if antes.mapas()[0]["saldo"] != "1000.00" {
		t.Fatal(antes.mapas())
	}
	for _, report := range []string{"plano-de-contas", "centros-de-custo", "contas-bancarias"} {
		consulta := q
		if report == "contas-bancarias" {
			consulta = "?ate=2026-12-31&loja_id=" + x.lojaA
		}
		u := usuarioComLojas(t, h, c, "R10 "+report, []string{"relatorios.financeiro.ver"}, []string{x.lojaA})
		expect(t, u.do("GET", "/v1/relatorios/"+report+consulta, nil), 403)
		u = usuarioComLojas(t, h, c, "R10 loja "+report, []string{"financeiro.*", "relatorios.financeiro.ver"}, []string{x.lojaA})
		expect(t, u.do("GET", "/v1/relatorios/"+report+strings.Replace(consulta, x.lojaA, x.lojaB, 1), nil), 403)
		csv := c.do("GET", "/v1/relatorios/"+report+"/exportar"+consulta+"&formato=csv", nil)
		expect(t, csv, 200)
		if len(csv.Body) == 0 {
			t.Fatal("CSV vazio")
		}
	}
	outra, _ := h.empresa("R10 Outra")
	for _, report := range []string{"plano-de-contas", "centros-de-custo"} {
		res := gerarRel(t, outra, "/v1/relatorios/"+report+"?de=2026-12-01&ate=2026-12-31")
		if (report == "centros-de-custo" && res.Total != 0) || (report == "plano-de-contas" && valorCartao(t, res, "Saldo l\u00edquido") != "0.00") {
			t.Fatal("vazamento")
		}
	}
	expect(t, outra.do("GET", "/v1/relatorios/contas-bancarias?conta_bancaria_id="+b.conta2, nil), 422)
	sess := h.sessaoMCPNome(t, c, "R10", "mcp:read")
	for _, report := range []string{"plano-de-contas", "centros-de-custo", "contas-bancarias"} {
		f := map[string]string{"ate": "2026-12-31", "loja_id": x.lojaA}
		query := "?ate=2026-12-31&loja_id=" + x.lojaA
		if report != "contas-bancarias" {
			f["de"] = "2026-12-01"
			query += "&de=2026-12-01"
		}
		http := gerarRel(t, c, "/v1/relatorios/"+report+query)
		res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": report, "filtros": f}})
		if err != nil || res.IsError {
			t.Fatalf("MCP: %v %v", err, res)
		}
		var got relResp
		if err := json.Unmarshal([]byte(textoMCP(res)), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(http, got) {
			t.Fatalf("HTTP != MCP: %+v / %+v", http, got)
		}
	}
}

func TestRelatoriosR10CentavosHierarquia(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R10 centavos")
	c := x.admin
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "100,01"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO lancamento_rateios(tenant_id,lancamento_id,ordem,plano_conta_id,centro_custo_id,percentual,valor) SELECT tenant_id,id,n,$2::uuid,$3::uuid,p,v FROM lancamentos CROSS JOIN (VALUES (1,33.33,33.33),(2,33.33,33.33),(3,33.34,33.35)) AS partes(n,p,v) WHERE id=$1`, id, b.despesa, b.centro)
	if err != nil {
		t.Fatal(err)
	}
	q := "?de=2026-12-01&ate=2026-12-31&per_page=500&loja_id=" + x.lojaA
	centro := gerarRel(t, c, "/v1/relatorios/centros-de-custo"+q)
	got := centro.coluna(5)
	if strings.Join(got, ",") != "-33.33,-33.33,-33.35" {
		t.Fatal(got)
	}
	csv := c.do("GET", "/v1/relatorios/centros-de-custo/exportar"+q+"&formato=csv", nil)
	expect(t, csv, 200)
	if strings.Count(string(csv.Body), "-33.33") != 2 || !strings.Contains(string(csv.Body), "-33.35") {
		t.Fatalf("CSV: %s", csv.Body)
	}
	// Receita e despesa sob o mesmo ancestral; baixa estornada fora do vencimento.
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "10,00"}))
	expect(t, r, 201)
	_, err = h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET plano_conta_id=$2 WHERE id=$1`, r.M()["id"], b.despesa2)
	if err != nil {
		t.Fatal(err)
	}
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "50,00", "vencimento": "2027-01-10"}))
	expect(t, r, 201)
	est := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+est+"/baixas", map[string]any{"valor": "50,00", "data": "2026-12-10"}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+est+"/cancelar-confirmacao", map[string]any{}), 200)
	var pai string
	for _, pc := range lista(t, c, "/v1/financeiro/plano-contas") {
		if pc["codigo"] == "1.1" {
			pai = pc["id"].(string)
		}
	}
	for _, f := range []string{"", "&plano_conta_id=" + pai} {
		p := gerarRel(t, c, "/v1/relatorios/plano-de-contas"+q+f)
		if valorCartao(t, p, "Despesas") != "-100.01" || valorCartao(t, p, "Receitas") != "10.00" || valorCartao(t, p, "Saldo l\u00edquido") != "-90.01" {
			t.Fatal(p.Cartoes)
		}
		vistos := map[string]bool{}
		for _, l := range p.mapas() {
			vistos[l["classificacao"]] = true
			switch l["classificacao"] {
			case "1", "1.1":
				if l["valor"] != "-90.01" || l["quantidade"] != "2" {
					t.Fatal(l)
				}
			case "1.1.1":
				if l["valor"] != "-100.01" || l["quantidade"] != "1" {
					t.Fatal(l)
				}
			case "1.1.2":
				if l["valor"] != "10.00" {
					t.Fatal(l)
				}
			case "2.1.1":
				if l["valor"] != "0.00" || l["quantidade"] != "0" {
					t.Fatal(l)
				}
			}
		}
		for _, codigo := range []string{"1", "1.1", "1.1.1", "1.1.2", "2.1.1"} {
			if !vistos[codigo] {
				t.Fatalf("Classificação ausente: %s", codigo)
			}
		}
	}
	// Conta compartilhada: inicial inteiro, movimentos apenas da loja permitida.
	_, err = h.db.Sys.Exec(context.Background(), `INSERT INTO conta_bancaria_lojas(tenant_id,conta_id,loja_id) SELECT tenant_id,id,$2 FROM contas_bancarias WHERE id=$1 ON CONFLICT DO NOTHING`, b.conta2, x.lojaA)
	if err != nil {
		t.Fatal(err)
	}

	for i, cli := range []*client{c, x.adminB} {
		valor := []string{"7,00", "11,00"}[i]
		r := cli.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": valor, "conta_bancaria_id": b.conta2}))
		expect(t, r, 201)
		expect(t, cli.do("POST", "/v1/financeiro/contas-a-receber/"+r.M()["id"].(string)+"/baixas", map[string]any{"valor": valor, "data": "2026-12-10"}), 200)
	}
	u := usuarioComLojas(t, h, c, "R10 saldo", []string{"financeiro.*", "relatorios.financeiro.ver"}, []string{x.lojaA})
	banco := gerarRel(t, u, "/v1/relatorios/contas-bancarias?ate=2026-12-31&loja_id="+x.lojaA+"&conta_bancaria_id="+b.conta2)
	if banco.Total != 1 || banco.mapas()[0]["saldo"] != "1007.00" {
		t.Fatal(banco.mapas())
	}
	pagina := gerarRel(t, c, "/v1/relatorios/contas-bancarias?sort=saldo&order=desc&per_page=1")
	if len(pagina.linhas()) != 1 || pagina.Total < 2 {
		t.Fatal(pagina)
	}
}
