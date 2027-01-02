package app_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/relatorios"
)

// CRED-03: o relatório «Crédito dos clientes» usa a mesma conta da ficha (limite_em_uso, limite_comprometido), respeita a loja
// do usuário (S-04), filtra por «acima do limite», «acima de N %» e «sem limite» e sai igual pelo MCP.
func TestRelatorioCreditoClientes(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Credito Clientes")
	// uma empresa só: a base financeira é a mesma; a loja B usa uma conta disponível nela (montarFin duas vezes repetiria o nome da conta)
	bA := montarFin(t, x.admin)
	bB := bA
	bB.conta = contaNaLoja(t, x.adminB, "Banco Loja B")
	novo := func(nome, limite string) string {
		r := x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome})
		expect(t, r, 201)
		id := r.M()["id"].(string)
		if limite != "" {
			var ficha map[string]any
			x.admin.do("GET", "/v1/clientes/"+id, nil).JSON(&ficha)
			for _, k := range []string{"id", "codigo", "papel", "criado_em", "criado_por", "atualizado_em", "documento_formatado", "situacao", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido"} {
				delete(ficha, k)
			}
			ficha["limite_credito"] = limite
			expect(t, x.admin.do("PUT", "/v1/clientes/"+id, ficha), 200)
		}
		return id
	}
	deve := func(c *client, b finBase, cli, valor string) {
		expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": cli, "valor": valor, "vencimento": "2099-01-10"})), 201)
	}
	alto, baixo, semLimite := novo("Credito Alto", "600"), novo("Credito Baixo", "1000"), novo("Credito Sem Limite", "")
	novo("Credito Sem Divida", "300")
	deve(x.adminB, bB, alto, "500,00")
	deve(x.admin, bA, alto, "200,00")
	deve(x.admin, bA, baixo, "100,00")
	deve(x.adminB, bB, semLimite, "300,00")

	const path = "/v1/relatorios/credito-clientes"
	linhas := func(c *client, query string) map[string]map[string]string {
		t.Helper()
		rel := gerarRel(t, c, path+query)
		out := map[string]map[string]string{}
		for _, l := range rel.Blocos[0].Linhas {
			m := map[string]string{}
			for i, col := range rel.Blocos[0].Colunas {
				m[col.ID] = l[i]
			}
			out[m["cliente"]] = m
		}
		if len(out) != rel.Total {
			t.Fatalf("%s: %d linhas para total %d", query, len(out), rel.Total)
		}
		return out
	}

	// padrão: só quem tem limite; ordenado pelo % usado, do maior para o menor
	rel := gerarRel(t, x.admin, path)
	if rel.Total != 3 || rel.Blocos[0].Linhas[0][0] != "Credito Alto" {
		t.Fatalf("padrão: total %d, linhas %v", rel.Total, rel.Blocos[0].Linhas)
	}
	todos := linhas(x.admin, "")
	a := todos["Credito Alto"]
	if a["limite"] != "600.00" || a["em_uso"] != "700.00" || a["comprometido"] != "0.00" || a["disponivel"] != "-100.00" || a["percentual"] != "116.67" {
		t.Fatalf("cliente acima do limite: %v", a)
	}
	if b := todos["Credito Baixo"]; b["em_uso"] != "100.00" || b["disponivel"] != "900.00" || b["percentual"] != "10.00" {
		t.Fatalf("cliente dentro do limite: %v", b)
	}
	if s := todos["Credito Sem Divida"]; s["em_uso"] != "0.00" || s["percentual"] != "0.00" {
		t.Fatalf("cliente sem dívida: %v", s)
	}
	if _, ok := todos["Credito Sem Limite"]; ok {
		t.Fatal("cliente sem limite só aparece no filtro")
	}
	// os números são os da ficha
	for nome, id := range map[string]string{"Credito Alto": alto, "Credito Baixo": baixo} {
		f := x.admin.do("GET", "/v1/clientes/"+id, nil).M()
		if f["limite_em_uso"] != todos[nome]["em_uso"] || f["limite_comprometido"] != todos[nome]["comprometido"] {
			t.Fatalf("%s: ficha %v/%v, relatório %v/%v", nome, f["limite_em_uso"], f["limite_comprometido"], todos[nome]["em_uso"], todos[nome]["comprometido"])
		}
	}
	// filtros
	if l := linhas(x.admin, "?acima_limite=sim"); len(l) != 1 || l["Credito Alto"] == nil {
		t.Fatalf("acima do limite: %v", l)
	}
	if l := linhas(x.admin, "?acima_percentual=5"); len(l) != 2 || l["Credito Sem Divida"] != nil {
		t.Fatalf("acima de 5%%: %v", l)
	}
	if l := linhas(x.admin, "?sem_limite=sim"); len(l) != 1 || l["Credito Sem Limite"]["em_uso"] != "300.00" || l["Credito Sem Limite"]["limite"] != "" {
		t.Fatalf("sem limite: %v", l)
	}
	expect(t, x.admin.do("GET", path+"?acima_percentual=abc", nil), 422)
	// ordenação e paginação
	pag := gerarRel(t, x.admin, path+"?sort=cliente&order=asc&per_page=2&page=2")
	if pag.Total != 3 || len(pag.Blocos[0].Linhas) != 1 || pag.Blocos[0].Linhas[0][0] != "Credito Sem Divida" {
		t.Fatalf("página 2: %v", pag.Blocos[0].Linhas)
	}
	// loja filtrada: o em uso é só o da loja, como na ficha de quem não vê todas
	if l := linhas(x.admin, "?loja_id="+x.lojaB); l["Credito Alto"]["em_uso"] != "500.00" || l["Credito Baixo"]["em_uso"] != "0.00" {
		t.Fatalf("loja B: %v", l)
	}
	soA := usuarioComLojas(t, h, x.admin, "Credito loja A", []string{"relatorios.financeiro.ver", "cadastros.clientes.ver", "financeiro.receber.ver"}, []string{x.lojaA})
	restrito := linhas(soA, "")
	if restrito["Credito Alto"]["em_uso"] != "200.00" || restrito["Credito Alto"]["percentual"] != "33.33" {
		t.Fatalf("usuário da loja A vê a dívida da B: %v", restrito["Credito Alto"])
	}
	// REGRAS-78: na ficha, o que ocupa o limite é o da empresa (para o disponível); o relatório segue por loja
	if f := soA.do("GET", "/v1/clientes/"+alto, nil).M(); f["limite_em_uso"] != todos["Credito Alto"]["em_uso"] || f["em_aberto"] != restrito["Credito Alto"]["em_uso"] {
		t.Fatalf("ficha do usuário restrito: em uso %v, em aberto %v", f["limite_em_uso"], f["em_aberto"])
	}
	expect(t, soA.do("GET", path+"?loja_id="+x.lojaB, nil), 403)
	// sem a permissão financeira o relatório não abre
	semFin := usuarioComLojas(t, h, x.admin, "Credito sem financeiro", []string{"cadastros.clientes.ver"}, []string{x.lojaA})
	expect(t, semFin.do("GET", path, nil), 403)
	// outra empresa não vê estes clientes
	outra, _ := h.empresa("Outra empresa de crédito")
	if gerarRel(t, outra, path).Total != 0 {
		t.Fatal("cliente de outra empresa apareceu")
	}

	// MCP: o mesmo relatório pelo gerar_relatorio
	s := h.sessaoMCP(t, x.admin)
	m, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "credito-clientes", "filtros": map[string]string{"acima_limite": "sim"}}})
	if err != nil {
		t.Fatal(err)
	}
	var viaMCP relatorios.RelatorioResultado
	if m.IsError || json.Unmarshal([]byte(textoMCP(m)), &viaMCP) != nil || viaMCP.Total != 1 || len(viaMCP.Blocos) == 0 || viaMCP.Blocos[0].Linhas[0][0] != "Credito Alto" {
		t.Fatalf("MCP difere do relatório HTTP: %s", textoMCP(m))
	}
}
