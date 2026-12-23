package app_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Campos extras como colunas e filtro nos relatórios de cadastros e de lançamentos, e na lista de contas a pagar.
func TestRelatoriosCamposExtras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rel Extras")
	outra, _ := h.empresa("Rel Extras outra")

	campo := func(cli *client, entidade, nome, tipo string, opcoes ...string) string {
		t.Helper()
		r := cli.do("POST", "/v1/campos-extras", map[string]any{"entidade": entidade, "nome": nome, "tipo": tipo, "opcoes": opcoes})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	col := func(id string) string { return "extra_" + strings.ReplaceAll(id, "-", "") }

	// empresa sem campo extra: o relatório não oferece o filtro nem a coluna
	expect(t, outra.do("GET", "/v1/relatorios/clientes?campo_extra=0199aaaa-0000-7000-8000-000000000001&valor_extra=x", nil), 422)

	ramo := campo(c, "cliente", "Ramo", "lista", "Padaria", "Mercado")
	for nome, v := range map[string][2]string{"Ana Extras": {"52998224725", "Padaria"}, "Bia Extras": {"11144477735", "Mercado"}} {
		p := clientePF(v[0], nome, "Salvador")
		p["campos_extras"] = map[string]any{ramo: v[1]}
		expect(t, c.do("POST", "/v1/clientes", p), 201)
	}
	g := gerarRel(t, c, "/v1/relatorios/clientes?colunas=nome,"+col(ramo)+"&campo_extra="+ramo+"&valor_extra=pada")
	if g.Total != 1 || g.linhas()[0][0] != "Ana Extras" || g.linhas()[0][1] != "Padaria" {
		t.Fatal("clientes por campo extra", g.Total, g.linhas())
	}
	if g := gerarRel(t, c, "/v1/relatorios/clientes?colunas=nome"); g.Total != 2 {
		t.Fatal("sem filtro", g.Total)
	}
	expect(t, c.do("GET", "/v1/relatorios/clientes/exportar?formato=csv&colunas=nome,"+col(ramo), nil), 200)
	// o campo de uma empresa não vale na outra
	expect(t, outra.do("GET", "/v1/relatorios/clientes?colunas="+col(ramo), nil), 422)

	for rel, rota := range map[string]string{"fornecedores": "fornecedores", "transportadoras": "transportadoras"} {
		ent := map[string]string{"fornecedores": "fornecedor", "transportadoras": "transportadora"}[rel]
		id := campo(c, ent, "Código antigo", "texto")
		p := clientePF("52998224725", "Pessoa Extras", "Salvador")
		p["campos_extras"] = map[string]any{id: "A-9"}
		expect(t, c.do("POST", "/v1/"+rota, p), 201)
		g := gerarRel(t, c, "/v1/relatorios/"+rel+"?colunas="+col(id)+"&campo_extra="+id+"&valor_extra=a-9")
		if g.Total != 1 || g.linhas()[0][0] != "A-9" {
			t.Fatal(rel, g.Total, g.linhas())
		}
	}

	cor := campo(c, "produto", "Cor", "texto")
	expect(t, c.do("POST", "/v1/produtos", map[string]any{"nome": "Caneta Extras", "custo": "1,00", "campos_extras": map[string]any{cor: "Azul"}, "lojas": []map[string]any{{"loja_id": lojaAtual(c)}}}), 201)
	expect(t, c.do("POST", "/v1/produtos", map[string]any{"nome": "Lapis Extras", "custo": "1,00", "lojas": []map[string]any{{"loja_id": lojaAtual(c)}}}), 201)
	g = gerarRel(t, c, "/v1/relatorios/produtos?colunas=nome,"+col(cor)+"&campo_extra="+cor+"&valor_extra=azul")
	if g.Total != 1 || g.linhas()[0][1] != "Azul" {
		t.Fatal("produtos por campo extra", g.Total, g.linhas())
	}

	b := montarFin(t, c)
	contrato := campo(c, "lancamento", "Contrato", "multipla", "CT-1", "CT-2")
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"campos_extras": map[string]any{contrato: []string{"CT-1", "CT-2"}}})), 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"descricao": "Sem contrato"})), 201)
	g = gerarRel(t, c, "/v1/relatorios/contas-a-pagar?de=2026-12-01&ate=2026-12-31&colunas=descricao,"+col(contrato)+"&campo_extra="+contrato+"&valor_extra=CT-2")
	if g.Total != 1 || g.linhas()[0][1] != "CT-1; CT-2" {
		t.Fatal("contas a pagar por campo extra", g.Total, g.linhas())
	}
	g = gerarRel(t, c, "/v1/relatorios/extrato?de=2026-12-01&ate=2026-12-31&campo_extra="+contrato+"&valor_extra=CT-1")
	if g.Total != 1 {
		t.Fatal("extrato por campo extra", g.Total)
	}
	l := c.do("GET", "/v1/financeiro/contas-a-pagar?de=2026-12-01&ate=2026-12-31&campo_extra="+contrato+"&valor_extra=CT-2", nil).M()
	if l["total"].(float64) != 1 {
		t.Fatal("lista por campo extra", l["total"])
	}

	// sim/não, número e data: o que a pessoa digita vai ao formato guardado, igual na lista, no relatório e no MCP
	conferido := campo(c, "lancamento", "Conferido", "sim_nao")
	peso := campo(c, "lancamento", "Peso", "numero")
	prazo := campo(c, "lancamento", "Prazo", "data")
	for descricao, v := range map[string]map[string]any{
		"Conferida":     {conferido: "sim", peso: 1.5, prazo: "2026-12-31"},
		"Nao conferida": {conferido: "nao", peso: 2, prazo: "2026-01-15"},
	} {
		expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"descricao": descricao, "campos_extras": v})), 201)
	}
	for _, caso := range []struct{ campo, valor, quer string }{
		{conferido, "sim", "Conferida"}, {conferido, "Sim", "Conferida"}, {conferido, "nao", "Nao conferida"}, {conferido, "não", "Nao conferida"},
		{peso, "1,5", "Conferida"}, {prazo, "31/12/2026", "Conferida"}, {prazo, "2026-01", "Nao conferida"},
	} {
		filtro := "de=2026-12-01&ate=2026-12-31&campo_extra=" + caso.campo + "&valor_extra=" + url.QueryEscape(caso.valor)
		x := c.do("GET", "/v1/financeiro/contas-a-pagar?"+filtro, nil).M()
		if itens := x["items"].([]any); len(itens) != 1 || itens[0].(map[string]any)["descricao"] != caso.quer {
			t.Errorf("lista, valor %q: %v", caso.valor, x["items"])
		}
		if g := gerarRel(t, c, "/v1/relatorios/contas-a-pagar?colunas=descricao&"+filtro); g.Total != 1 || g.linhas()[0][0] != caso.quer {
			t.Errorf("relatório, valor %q: %d %v", caso.valor, g.Total, g.linhas())
		}
	}
	// nos arquivos, o campo de data sai DD/MM/AAAA
	r := c.do("GET", "/v1/relatorios/contas-a-pagar/exportar?formato=csv&de=2026-12-01&ate=2026-12-31&colunas=descricao,"+col(prazo), nil)
	expect(t, r, 200)
	if corpo := string(r.Body); !strings.Contains(corpo, "31/12/2026") || !strings.Contains(corpo, "15/01/2026") || strings.Contains(corpo, "2026-12-31") {
		t.Fatalf("data do campo personalizado no CSV: %s", corpo)
	}
	s := h.sessaoMCP(t, c)
	res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_contas_a_pagar", Arguments: map[string]any{"de": "2026-12-01", "ate": "2026-12-31", "campo_extra": conferido, "valor_extra": "sim"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"descricao":"Conferida"`) || strings.Contains(textoMCP(res), `"descricao":"Nao conferida"`) {
		t.Fatalf("listar_contas_a_pagar por sim/não: %s", textoMCP(res))
	}
}

// Campo de escolha: o valor igual a uma opção é exato («P» não acha «PP»); um pedaço de filtro antigo continua valendo como «contém».
func TestCampoExtraDeEscolhaExato(t *testing.T) {
	h := setup(t)
	c := h.signup("Loja Exato", "Admin", "admin@exato.nitrous.test")
	campo := func(cli *client, entidade, nome, tipo string, opcoes ...string) string {
		t.Helper()
		r := cli.do("POST", "/v1/campos-extras", map[string]any{"entidade": entidade, "nome": nome, "tipo": tipo, "opcoes": opcoes})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	tam := campo(c, "produto", "Tamanho", "lista", "P", "PP", "Grande")
	lote := campo(c, "produto", "Lote", "numero")
	for _, p := range []struct {
		nome, tam string
		lote      float64
	}{{"Camisa P", "P", 1000}, {"Camisa PP", "PP", 1.5}, {"Camisa G", "Grande", 2}} {
		expect(t, c.do("POST", "/v1/produtos", map[string]any{"nome": p.nome, "custo": "1,00", "campos_extras": map[string]any{tam: p.tam, lote: p.lote}, "lojas": []map[string]any{{"loja_id": lojaAtual(c)}}}), 201)
	}
	for _, caso := range []struct {
		campo, valor string
		quer         int
	}{{tam, "P", 1}, {tam, "p", 1}, {tam, "PP", 1}, {tam, "rand", 1}, {lote, "1.000", 1}, {lote, "1.5", 1}, {lote, "1,5", 1}} {
		x := c.do("GET", "/v1/produtos?campo_extra_id="+caso.campo+"&campo_extra_valor="+url.QueryEscape(caso.valor), nil).M()
		if int(x["total"].(float64)) != caso.quer {
			t.Errorf("valor %q: total %v, quer %d", caso.valor, x["total"], caso.quer)
		}
	}
}
