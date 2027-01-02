package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acessolog"
)

// SUGESTOES-63: a busca devolve a variação, então ajuste, transferência e compra precisam abrir a linha dela pelo id,
// salvar e movimentar o estoque na própria variação. Edição e demais telas seguem pelo produto pai.
func TestVariacaoNasOperacoesDeEstoque(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Variacao")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Anexa"})
	expect(t, r, 201)
	anexa := r.M()["id"].(string)

	r = c.do("POST", "/v1/produtos", produto(b, "Amaciante", map[string]any{"possui_variacoes": true,
		"variacoes": []map[string]any{{"variacao": "Lavanda", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "8"}}}}}))
	expect(t, r, 201)
	pai := r.M()["id"].(string)
	variacao := r.M()["variacoes"].([]any)[0].(map[string]any)["id"].(string)

	consulta := func(operacao string) string {
		return "/v1/produtos/" + variacao + "/para-operacao-estoque?operacao=" + operacao
	}
	saldoDe := func(loja string) string {
		t.Helper()
		r := c.do("GET", consulta("ajuste"), nil)
		expect(t, r, 200)
		for _, l := range r.M()["lojas"].([]any) {
			if m := l.(map[string]any); m["loja_id"] == loja {
				return decimal.RequireFromString(m["atual"].(string)).String()
			}
		}
		return "sem loja"
	}

	for _, operacao := range []string{"compra", "ajuste", "transferencia"} {
		r := c.do("GET", consulta(operacao), nil)
		expect(t, r, 200)
		d := r.M()
		if d["id"] != variacao || d["nome"] != "Amaciante - Lavanda" || d["possui_variacoes"] != false || d["unidade_sigla"] == "" ||
			d["custo"] != "10.00" || d["custo_final"] != "12.00" || d["controla_lote"] != false {
			t.Fatalf("variação para %s: %s", operacao, r.Body)
		}
	}
	// o produto pai segue identificado como quem tem variações (as telas pedem a variação) e a ficha continua só pelo pai
	if r := c.do("GET", "/v1/produtos/"+pai+"/para-operacao-estoque?operacao=ajuste", nil); r.Status != 200 || r.M()["possui_variacoes"] != true {
		t.Fatalf("produto pai: %d %s", r.Status, r.Body)
	}
	expect(t, c.do("GET", "/v1/produtos/"+variacao, nil), 404)
	expect(t, c.do("GET", "/v1/produtos/"+variacao+"/embalagens", nil), 200)

	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": variacao, "quantidade": "5"}}}), 201)
	if s := saldoDe(b.loja); s != "13" {
		t.Fatalf("ajuste na variação: %s", s)
	}
	expect(t, c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": anexa,
		"itens": []map[string]any{{"item_id": variacao, "quantidade": "3"}}}), 201)
	if saldoDe(b.loja) != "10" || saldoDe(anexa) != "3" {
		t.Fatalf("transferência da variação: %s %s", saldoDe(b.loja), saldoDe(anexa))
	}
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	expect(t, c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05",
		"itens": []map[string]any{{"item_id": variacao, "quantidade": "24", "custo_unit": "10,00"}}}), 201)
	if s := saldoDe(b.loja); s != "34" {
		t.Fatalf("compra da variação: %s", s)
	}

	sem := usuarioComLojas(t, h, c, "Estoquista sem custo", []string{"estoque.ajustes.criar", "estoque.transferencias.criar", "estoque.compras.criar"}, []string{b.loja})
	for _, operacao := range []string{"compra", "ajuste", "transferencia"} {
		r := sem.do("GET", consulta(operacao), nil)
		expect(t, r, 200)
		d := r.M()
		if d["custo"] != nil || d["custo_final"] != nil {
			t.Fatalf("sem permissão de custo (%s): %s", operacao, r.Body)
		}
		for _, l := range d["lojas"].([]any) { // o saldo só vem na loja da pessoa, como no produto sem variação
			if m := l.(map[string]any); (m["atual"] != nil) != (m["loja_id"] == b.loja) {
				t.Fatalf("saldo fora da loja da pessoa (%s): %s", operacao, r.Body)
			}
		}
	}

	// MCP: o mesmo service. A linha de estoque pede permissão de lançamento, que a chave só tem com o escopo de gravação.
	got, err := chamarMCP(h.sessaoMCP(t, c, "mcp:read", "mcp:write"), "obter_item_para_operacao_estoque", map[string]any{"tipo": "produto", "id": variacao, "operacao": "ajuste"})
	if err != nil || !strings.Contains(jsonString(got), "Amaciante - Lavanda") {
		t.Fatalf("obter_item_para_operacao_estoque com variação: %v %v", got, err)
	}

	outra, _ := h.empresa("Mercado Vizinho Variacao")
	for _, operacao := range []string{"compra", "ajuste", "transferencia"} {
		expect(t, outra.do("GET", consulta(operacao), nil), 404)
	}
	_, err = chamarMCP(h.sessaoMCP(t, outra, "mcp:read", "mcp:write"), "obter_item_para_operacao_estoque", map[string]any{"tipo": "produto", "id": variacao, "operacao": "ajuste"})
	if err == nil || !strings.Contains(err.Error(), "não encontrad") {
		t.Fatalf("a variação de outra empresa não abre pelo MCP: %v", err)
	}

	// excluir o produto leva as variações
	expect(t, c.do("DELETE", "/v1/produtos/"+pai, nil), 204)
	expect(t, c.do("GET", consulta("ajuste"), nil), 404)
}

// SUGESTOES-63 (LGPD): o campo vazio confirma os clientes escolhidos pela lista, numa consulta só, sem registrar «ver» de
// cadastro que ninguém abriu. Quem foi excluído, anonimizado ou é de outra empresa não volta.
func TestEscolhidosDeClienteSemRegistroDeAcesso(t *testing.T) {
	x := novoP22(t, "Escolhidos sem registro")
	acessolog.UsarBanco(x.h.api)
	t.Cleanup(func() { acessolog.UsarBanco(nil) })
	x.modo(t, tudoAtivo17)
	c := x.admin
	criar := func(quem *client, nome string) (string, float64) {
		t.Helper()
		r := quem.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome})
		expect(t, r, 201)
		return r.M()["id"].(string), r.M()["codigo"].(float64)
	}
	fica, _ := criar(c, "Cliente que fica")
	excluido, _ := criar(c, "Cliente excluído")
	anonimo, codigo := criar(c, "Cliente anonimizado")
	criar(c, "Cliente fora dos escolhidos")
	outra, _ := x.h.empresa("Escolhidos da vizinha")
	alheio, _ := criar(outra, "Cliente da vizinha")
	expect(t, c.do("DELETE", "/v1/clientes/"+excluido, nil), 204)
	expect(t, c.do("POST", "/v1/clientes/"+anonimo+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + decimal.NewFromFloat(codigo).String()}), 200)

	vistos := func() int {
		t.Helper()
		if _, err := acessolog.Descarregar(context.Background()); err != nil {
			t.Fatal(err)
		}
		return contar(t, x.h, "SELECT count(*) FROM acesso_log WHERE tenant_id=$1 AND evento='ver' AND dominio='clientes'", x.tenant)
	}
	antes := vistos()
	r := c.do("GET", "/v1/clientes?sem_anonimizados=true&per_page=4&ids="+strings.Join([]string{fica, excluido, anonimo, alheio}, ","), nil)
	expect(t, r, 200)
	itens := r.M()["items"].([]any)
	if len(itens) != 1 || itens[0].(map[string]any)["id"] != fica || r.M()["total"].(float64) != 1 {
		t.Fatalf("só o que existe volta: %s", r.Body)
	}
	if n := vistos(); n != antes {
		t.Fatalf("confirmar os escolhidos gravou «ver»: %d antes, %d depois", antes, n)
	}
	// controle: abrir o cadastro continua registrado
	expect(t, c.do("GET", "/v1/clientes/"+fica, nil), 200)
	if n := vistos(); n != antes+1 {
		t.Fatalf("abrir o cadastro precisa registrar «ver»: %d antes, %d depois", antes, n)
	}
	// id ilegível é recusado (descartado, a lista voltaria inteira)
	expect(t, c.do("GET", "/v1/clientes?ids=nao-e-uuid", nil), 422)
}

// SUG-65: os recentes do campo de produto são conferidos pelos ids, numa consulta só, com as condições e as permissões da
// própria busca: sem o limite das sugestões, com as variações e para quem só vê serviços. O que deixou de ser selecionável
// não volta, e a lista só com separadores não vira a lista inteira.
func TestEscolhidosDeItemPorIDs(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado dos Recentes")
	b := carregarBase(t, c)
	criar := func(quem *client, rota string, corpo map[string]any) map[string]any {
		t.Helper()
		r := quem.do("POST", rota, corpo)
		expect(t, r, 201)
		return r.M()
	}
	var vivos []string
	for i := range 16 {
		vivos = append(vivos, criar(c, "/v1/produtos", produto(b, fmt.Sprintf("Caneca %02d", i), nil))["id"].(string))
	}
	comVariacao := criar(c, "/v1/produtos", produto(b, "Camiseta", map[string]any{"possui_variacoes": true,
		"variacoes": []map[string]any{{"variacao": "P", "estoque": []map[string]any{{"loja_id": b.loja, "atual": "2"}}}}}))
	pai := comVariacao["id"].(string)
	variacao := comVariacao["variacoes"].([]any)[0].(map[string]any)["id"].(string)
	servico := criar(c, "/v1/servicos", map[string]any{"nome": "Gravação", "valor_venda": "20", "lojas": []map[string]any{{"loja_id": b.loja}}})["id"].(string)
	inativo := criar(c, "/v1/produtos", produto(b, "Caneca inativa", map[string]any{"ativo": false}))["id"].(string)
	excluido := criar(c, "/v1/produtos", produto(b, "Caneca excluída", nil))["id"].(string)
	expect(t, c.do("DELETE", "/v1/produtos/"+excluido, nil), 204)
	outra, _ := h.empresa("Mercado Vizinho dos Recentes")
	alheio := criar(outra, "/v1/produtos", produto(carregarBase(t, outra), "Caneca alheia", nil))["id"].(string)

	quer := append(slices.Clone(vivos), variacao, servico)
	slices.Sort(quer)
	pedidos := strings.Join(append(slices.Clone(quer), pai, inativo, excluido, alheio), ",")
	voltaram := func(quem *client, consulta string) []string {
		t.Helper()
		r := quem.do("GET", "/v1/itens/sugestoes?"+consulta, nil)
		expect(t, r, 200)
		var l []struct {
			ID string `json:"id"`
		}
		r.JSON(&l)
		ids := []string{}
		for _, x := range l {
			ids = append(ids, x.ID)
		}
		slices.Sort(ids)
		return ids
	}
	if got := voltaram(c, "ids="+pedidos); !slices.Equal(got, quer) {
		t.Fatalf("os %d selecionáveis: %d %v", len(quer), len(got), got)
	}
	// o limite das sugestões não corta a conferência
	if got := voltaram(c, "limite=2&ids="+pedidos); len(got) != len(quer) {
		t.Fatalf("limite não se aplica aos ids: %d", len(got))
	}
	soServicos := usuarioComLojas(t, h, c, "Só serviços", []string{"itens.servicos.ver"}, []string{b.loja})
	if got := voltaram(soServicos, "ids="+pedidos); !slices.Equal(got, quer) {
		t.Fatalf("quem não vê produtos confere como a própria busca: %v", got)
	}
	semItens := usuarioComLojas(t, h, c, "Sem itens", []string{"estoque.ajustes.criar"}, []string{b.loja})
	expect(t, semItens.do("GET", "/v1/itens/sugestoes?ids="+pedidos, nil), 403)

	if got := voltaram(c, "ids=,"); len(got) != 0 {
		t.Fatalf("só separadores não é a lista inteira: %v", got)
	}
	for _, rota := range []string{"/v1/produtos?ids=,", "/v1/servicos?ids=,", "/v1/clientes?ids=,", "/v1/fornecedores?ids=%2C%2C", "/v1/campo/catalogo?ids=,"} {
		r := c.do("GET", rota, nil)
		expect(t, r, 200)
		if r.M()["total"].(float64) != 0 {
			t.Fatalf("%s: %s", rota, r.Body)
		}
	}
	expect(t, c.do("GET", "/v1/itens/sugestoes?ids=nao-e-uuid", nil), 422)
	expect(t, c.do("GET", "/v1/itens/sugestoes?ids="+strings.Repeat(vivos[0]+",", 51), nil), 422)

	// MCP: o mesmo service
	s := h.sessaoMCP(t, c)
	got, err := chamarMCP(s, "sugerir_itens", map[string]any{"busca": "", "ids": pedidos})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range quer {
		if !strings.Contains(jsonString(got), id) {
			t.Fatalf("sugerir_itens sem %s: %s", id, jsonString(got))
		}
	}
	for _, id := range []string{pai, inativo, excluido, alheio} {
		if strings.Contains(jsonString(got), id) {
			t.Fatalf("sugerir_itens devolveu o que não é selecionável (%s): %s", id, jsonString(got))
		}
	}
	got, err = chamarMCP(s, "sugerir_itens", map[string]any{"busca": "", "ids": ","})
	if err != nil || strings.Contains(jsonString(got), "Caneca") {
		t.Fatalf("sugerir_itens só com separadores: %v %v", err, jsonString(got))
	}
}
