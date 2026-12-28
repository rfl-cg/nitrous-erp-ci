package app_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xuri/excelize/v2"
)

type histSerie struct {
	ID, Nome, Atual string
	Pontos          []struct{ De, Para, Por, Origem, Detalhe, Canal string }
}

type histValores struct {
	Truncado     bool
	Precos       []histSerie
	Custos       []histSerie
	PodeVerCusto bool `json:"pode_ver_custo"`
}

func historicoDe(t *testing.T, c *client, rota, id string) histValores {
	t.Helper()
	r := c.do("GET", "/v1/"+rota+"/"+id+"/historico-valores", nil)
	expect(t, r, 200)
	var h histValores
	r.JSON(&h)
	return h
}

func serieDe(t *testing.T, ss []histSerie, id string) histSerie {
	t.Helper()
	for _, s := range ss {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("série %s não encontrada em %+v", id, ss)
	return histSerie{}
}

// IT-01: o preço de cada tabela e o custo aparecem na ordem em que mudaram, com quem mudou e de onde veio.
func TestHistoricoDeValoresDoItem(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Histórico de valores IT01")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Arroz 5 kg", map[string]any{"precos": []map[string]any{{"tabela_id": b.tabela, "valor": "20,00"}}}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/produtos/"+id, produto(b, "Arroz 5 kg", map[string]any{"precos": []map[string]any{{"tabela_id": b.tabela, "valor": "22,00"}}})), 200)
	expect(t, c.do("PUT", "/v1/produtos/"+id, produto(b, "Arroz 5 kg", map[string]any{"custo": "11,00", "precos": []map[string]any{{"tabela_id": b.tabela, "valor": "25,00"}}})), 200)
	// ajuste em massa: +10% sobre 25,00
	expect(t, c.do("POST", "/v1/tabelas-preco/ajustar", map[string]any{"tabela_id": b.tabela, "base": "valor_atual", "percentual": "10", "ids": []string{id}}), 200)

	hv := historicoDe(t, c, "produtos", id)
	if !hv.PodeVerCusto {
		t.Fatal("o dono vê custo")
	}
	p := serieDe(t, hv.Precos, b.tabela)
	var paras []string
	for _, x := range p.Pontos {
		paras = append(paras, x.Para)
	}
	if got := strings.Join(paras, ","); got != "20.00,22.00,25.00,27.50" || p.Atual != "27.50" {
		t.Fatalf("preços fora de ordem: %s (atual %s)", got, p.Atual)
	}
	if p.Pontos[0].Origem != "inicial" || p.Pontos[1].Origem != "ficha" || p.Pontos[1].De != "20.00" || p.Pontos[3].Origem != "ajuste_em_massa" || p.Pontos[3].De != "25.00" {
		t.Fatalf("origem ou de/para: %+v", p.Pontos)
	}
	if p.Pontos[1].Por == "" || p.Pontos[1].Por == "Sistema" {
		t.Fatalf("quem mudou: %+v", p.Pontos[1])
	}
	cad := serieDe(t, hv.Custos, "cadastro")
	if len(cad.Pontos) != 2 || cad.Pontos[0].Para != "10.00" || cad.Pontos[1].De != "10.00" || cad.Pontos[1].Para != "11.00" {
		t.Fatalf("custo do cadastro: %+v", cad.Pontos)
	}

	// custo por loja (OE-21): reavaliação à mão entra com o motivo
	expect(t, c.do("POST", "/v1/custos-estoque/reavaliacoes", map[string]any{"item_id": id, "loja_id": b.loja, "custo": "12,50", "motivo": "Frete rateado"}), 201)
	hv = historicoDe(t, c, "produtos", id)
	l := serieDe(t, hv.Custos, b.loja)
	if u := l.Pontos[len(l.Pontos)-1]; u.Origem != "reavaliacao" || u.Para != "12.5000" || u.Detalhe != "Frete rateado" {
		t.Fatalf("custo da loja: %+v", l.Pontos)
	}

	// sem relatorios.custos.ver: o preço continua e o custo some, do cadastro e das lojas
	sem := usuarioComLojas(t, h, c, "Itens sem custo hist", []string{"itens.produtos.ver"}, []string{b.loja})
	hs := historicoDe(t, sem, "produtos", id)
	if hs.PodeVerCusto || len(hs.Custos) != 0 || len(serieDe(t, hs.Precos, b.tabela).Pontos) != 4 {
		t.Fatalf("custo vazou ou preço sumiu: %+v", hs)
	}
	if strings.Contains(string(sem.do("GET", "/v1/produtos/"+id+"/historico-valores", nil).Body), "11.00") {
		t.Fatal("o custo apareceu no corpo da resposta")
	}
	// H1: quem vê só uma loja não lê o custo das outras
	rl := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Norte IT01"})
	expect(t, rl, 201)
	lojaB := rl.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/produtos/"+id, produto(b, "Arroz 5 kg", map[string]any{"custo": "11,00", "lojas": []map[string]any{{"loja_id": b.loja, "atual": "0"}, {"loja_id": lojaB, "atual": "0"}}, "precos": []map[string]any{{"tabela_id": b.tabela, "valor": "27,50"}}})), 200)
	expect(t, c.do("POST", "/v1/custos-estoque/reavaliacoes", map[string]any{"item_id": id, "loja_id": lojaB, "custo": "13,00", "motivo": "Norte"}), 201)
	hv = historicoDe(t, c, "produtos", id)
	serieDe(t, hv.Custos, lojaB)
	soA := usuarioComLojas(t, h, c, "So loja A hist", []string{"itens.produtos.ver", "relatorios.custos.ver"}, []string{b.loja})
	ha := historicoDe(t, soA, "produtos", id)
	serieDe(t, ha.Custos, b.loja)
	for _, s := range ha.Custos {
		if s.ID == lojaB {
			t.Fatalf("custo da loja sem acesso vazou: %+v", s)
		}
	}
	// M1: o recorte devolve só as mais recentes, na ordem, e avisa que cortou
	var corte histValores
	rc := c.do("GET", "/v1/produtos/"+id+"/historico-valores?limite=2", nil)
	expect(t, rc, 200)
	rc.JSON(&corte)
	pc := serieDe(t, corte.Precos, b.tabela)
	if !corte.Truncado || len(pc.Pontos) != 2 || pc.Pontos[1].Para != "27.50" {
		t.Fatalf("recorte: %+v", corte)
	}
	expect(t, c.do("GET", "/v1/produtos/"+id+"/historico-valores?desde=ontem", nil), 422)

	semVer := usuarioComLojas(t, h, c, "Sem ver itens hist", []string{"vendas.pedidos.ver"}, []string{b.loja})
	expect(t, semVer.do("GET", "/v1/produtos/"+id+"/historico-valores", nil), 403)
}

// IT-01: o item importado de planilha guarda a origem «importação»; o serviço tem um preço só.
func TestHistoricoDeValoresImportacaoEServico(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Histórico IT01 import")
	b := carregarBase(t, c)
	x := excelize.NewFile()
	linhas := [][]any{{"Produto", "Custo", "Preço"}, {"Suco 1 L", "4,00", "7,50"}}
	for i, row := range linhas {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		x.SetSheetRow("Sheet1", cell, &row)
	}
	buf, _ := x.WriteToBuffer()
	r := c.upload("/v1/produtos/importacoes", "produtos.xlsx", bytes.Clone(buf.Bytes()))
	expect(t, r, 201)
	imp := r.M()
	iid := imp["id"].(string)
	expect(t, c.do("PUT", "/v1/importacoes-itens/"+iid+"/mapeamento", map[string]any{"mapeamento": imp["mapeamento"]}), 200)
	expect(t, c.do("POST", "/v1/importacoes-itens/"+iid+"/confirmar", nil), 200)
	var page struct{ Items []map[string]any }
	c.do("GET", "/v1/produtos?q=suco", nil).JSON(&page)
	id := page.Items[0]["id"].(string)
	hv := historicoDe(t, c, "produtos", id)
	var achou bool
	for _, s := range hv.Precos {
		achou = achou || (len(s.Pontos) > 0 && s.Pontos[0].Origem == "importacao" && s.Pontos[0].Para == "7.50")
	}
	if !achou {
		t.Fatalf("origem importação: %+v", hv.Precos)
	}
	if cad := serieDe(t, hv.Custos, "cadastro"); cad.Pontos[0].Origem != "importacao" || cad.Pontos[0].Para != "4.00" {
		t.Fatalf("custo importado: %+v", cad.Pontos)
	}

	r = c.do("POST", "/v1/servicos", map[string]any{"nome": "Instalação", "valor_venda": "100,00", "custo": "30,00", "lojas": []map[string]any{{"loja_id": b.loja}}})
	expect(t, r, 201)
	sid := r.M()["id"].(string)
	hs := historicoDe(t, c, "servicos", sid)
	if v := serieDe(t, hs.Precos, "valor_venda"); v.Atual != "100.00" || v.Pontos[0].Para != "100.00" {
		t.Fatalf("preço do serviço: %+v", v)
	}
}

// IT-01: uma empresa não lê o histórico do item da outra; o agente (MCP) lê pela ferramenta própria.
func TestIsolamentoHistoricoValores(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Histórico IT01 A")
	o, _ := h.empresa("Histórico IT01 B")
	ba := carregarBase(t, a)
	r := a.do("POST", "/v1/produtos", produto(ba, "Só da A", nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, o.do("GET", "/v1/produtos/"+id+"/historico-valores", nil), 404)
	expect(t, o.do("GET", "/v1/servicos/"+id+"/historico-valores", nil), 404)

	s := h.sessaoMCP(t, a)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "historico_valores_produto", Arguments: map[string]any{"id": id}})
	// a chave de API não tem permissão de custos: o MCP nunca devolve custo
	if err != nil || res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"precos"`) || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"custos":[]`) {
		t.Fatalf("historico_valores_produto: %v %+v", err, res)
	}
}
