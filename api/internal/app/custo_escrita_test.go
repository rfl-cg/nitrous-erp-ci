package app_test

// custo-escrita-59: quem não vê o custo não o grava às cegas. O campo de custo, margem ou preço de fornecedor que essa pessoa preenche é
// recusado (tela, API, planilha e MCP, antes de virar pedido); em branco ou ausente, grava como sempre e o que estava gravado fica.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const recusa59 = "não permite ver o custo"

type escrita59 struct {
	cenario58r2
	tabela string
}

// montar59 é o produto com custo, despesas, preço de venda digitado e preço num fornecedor.
func montar59(t *testing.T, nome string) escrita59 {
	t.Helper()
	s := escrita59{cenario58r2: montar58r2(t, nome)}
	var tabs []map[string]any
	s.x.admin.do("GET", "/v1/tabelas-preco", nil).JSON(&tabs)
	for _, tab := range tabs {
		if tab["padrao"] == true {
			s.tabela = tab["id"].(string)
		}
	}
	expect(t, s.x.admin.do("PUT", "/v1/produtos/"+s.item, s.corpo(map[string]any{"custo": "83,77", "despesas_acessorias": "2,00",
		"outras_despesas": "1,00", "precos": []map[string]any{{"tabela_id": s.tabela, "valor": "150,00"}},
		"fornecedores": []map[string]any{{"fornecedor_id": s.forn, "preco": "99,37"}}})), 200)
	return s
}

// corpo é o que a tela de quem não vê o custo manda: os campos de custo ausentes.
func (s escrita59) corpo(extra map[string]any) map[string]any {
	p := produto(s.b, "Café torrado 1 kg", extra)
	for _, k := range []string{"custo", "despesas_acessorias"} {
		if _, ok := extra[k]; !ok {
			delete(p, k)
		}
	}
	return p
}

// gravado resume o que quem vê o custo lê: é o que nenhuma recusa pode mudar.
func (s escrita59) gravado(t *testing.T) string {
	t.Helper()
	p := s.x.admin.do("GET", "/v1/produtos/"+s.item, nil).M()
	var fornecedores []string
	for _, f := range p["fornecedores"].([]any) {
		fornecedores = append(fornecedores, fmt.Sprint(f.(map[string]any)["preco"]))
	}
	return fmt.Sprintf("custo=%v despesas=%v outras=%v medio=%v preco=%v fornecedores=%v", p["custo"], p["despesas_acessorias"],
		p["outras_despesas"], p["custo_medio"], p["precos"].([]any)[0].(map[string]any)["valor"], fornecedores)
}

func (s escrita59) motivoPerda(t *testing.T) string {
	t.Helper()
	var ms []map[string]any
	s.x.admin.do("GET", "/v1/motivos-perda-estoque", nil).JSON(&ms)
	return ms[0]["id"].(string)
}

func recusado59(t *testing.T, onde string, r resp) {
	t.Helper()
	if r.Status != 422 || !strings.Contains(string(r.Body), recusa59) {
		t.Errorf("%s: esperava 422 «%s», veio %d %.300s", onde, recusa59, r.Status, r.Body)
	}
}

func TestCustoOcultoEscritaRecusada(t *testing.T) {
	s := montar59(t, "Custo Escrita HTTP")
	autor, _ := s.semCusto(t, "Autor sem custo")
	rota := "/v1/produtos/" + s.item
	antes := s.gravado(t)
	entrada := []map[string]any{{"item_id": s.item, "quantidade": "10", "custo_unit": "1,00"}}

	for _, c := range []struct {
		onde, metodo, rota string
		corpo              map[string]any
	}{
		{"produto: custo", "PUT", rota, s.corpo(map[string]any{"custo": "12,00"})},
		{"produto: despesas acessórias", "PUT", rota, s.corpo(map[string]any{"despesas_acessorias": "3,00"})},
		{"produto: outras despesas", "PUT", rota, s.corpo(map[string]any{"outras_despesas": "4,00"})},
		{"produto: margem", "PUT", rota, s.corpo(map[string]any{"precos": []map[string]any{{"tabela_id": s.tabela, "lucro_pct": "10"}}})},
		{"produto: preço do fornecedor", "PUT", rota, s.corpo(map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": s.forn, "preco": "1,11"}}})},
		{"preço do fornecedor", "PUT", rota + "/precos-fornecedor/" + s.forn, map[string]any{"preco": "1,11", "desconto_pct": "5"}},
		{"ajuste de entrada", "POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": entrada}},
		{"perda", "POST", "/v1/ajustes-estoque/perdas", map[string]any{"motivo_id": s.motivoPerda(t), "itens": entrada}},
		{"reavaliação", "POST", "/v1/custos-estoque/reavaliacoes", map[string]any{"item_id": s.item, "loja_id": s.b.loja, "custo": "1,00", "motivo": "teste"}},
		{"reavaliação em lote", "POST", "/v1/custos-estoque/reavaliacoes/lote", map[string]any{"motivo": "teste",
			"itens": []map[string]any{{"item_id": s.item, "loja_id": s.b.loja, "custo": "1,00"}}}},
		{"ajuste em massa sobre o custo", "POST", "/v1/tabelas-preco/ajustar", map[string]any{"tabela_id": s.tabela, "base": "custo", "percentual": "10"}},
	} {
		recusado59(t, c.onde, autor.do(c.metodo, c.rota, c.corpo))
		if agora := s.gravado(t); agora != antes {
			t.Fatalf("%s mudou o gravado: %s -> %s", c.onde, antes, agora)
		}
	}

	// A planilha que atualiza o produto existente recusa a linha com custo; o resto da planilha entra.
	codigo := s.x.admin.do("GET", rota, nil).M()["codigo"].(string)
	lote := lancaMigracao(t, autor, "tipo=itens&tipo_item=produto", "custos.csv",
		[]byte("Código;Nome;Preço de Custo\n"+codigo+";Café torrado 1 kg;\"1,00\"\nNOVO59;Produto da planilha;\"4,44\"\n"))
	id := lote["id"].(string)
	p := previaMigracao(t, autor, id, nil)
	b, _ := json.Marshal(p)
	if num(p, "com_erro") != 1 || num(p, "criar") != 1 || !strings.Contains(string(b), recusa59) {
		t.Errorf("prévia da planilha: %s", b)
	}
	expect(t, autor.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil), 200)
	if agora := s.gravado(t); agora != antes {
		t.Fatalf("planilha mudou o gravado: %s -> %s", antes, agora)
	}

	// Em branco, ausente ou o null que a tela manda no preço do fornecedor: grava como sempre e o que estava fica.
	expect(t, autor.do("PUT", rota, s.corpo(map[string]any{"custo": "", "despesas_acessorias": "", "outras_despesas": "",
		"precos":       []map[string]any{{"tabela_id": s.tabela, "valor": "150,00"}},
		"fornecedores": []map[string]any{{"fornecedor_id": s.forn, "preco": nil}}})), 200)
	if agora := s.gravado(t); agora != antes {
		t.Errorf("salvar em branco mudou o gravado: %s -> %s", antes, agora)
	}
	// Sem a lista de preços, o preço de venda não é recalculado sobre o custo (que o entregaria).
	expect(t, autor.do("PUT", rota, s.corpo(map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": s.forn}}})), 200)
	if agora := s.gravado(t); agora != antes {
		t.Errorf("salvar sem preços mudou o gravado: %s -> %s", antes, agora)
	}
	// Cadastrar com o próprio custo, ajustar sem custo e reajustar sobre o preço continuam.
	novo := autor.do("POST", "/v1/produtos", produto(s.b, "Produto do autor", map[string]any{"custo": "12,00", "despesas_acessorias": "3,00"}))
	expect(t, novo, 201)
	expect(t, autor.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada",
		"itens": []map[string]any{{"item_id": s.item, "quantidade": "1"}}}), 201)
	expect(t, autor.do("POST", "/v1/tabelas-preco/ajustar", map[string]any{"tabela_id": s.tabela, "base": "valor_atual", "percentual": "0",
		"ids": []string{s.item}}), 200)

	// Quem vê o custo grava como antes.
	expect(t, s.x.admin.do("PUT", rota+"/precos-fornecedor/"+s.forn, map[string]any{"preco": "98,00"}), 200)
	expect(t, s.x.admin.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": entrada}), 201)
	expect(t, s.x.admin.do("PUT", rota, s.corpo(map[string]any{"custo": "12,00"})), 200)
}

func TestCustoOcultoEscritaPeloAgente(t *testing.T) {
	s := montar59(t, "Custo Escrita MCP")
	x, h := s.x, s.x.h
	regrasMCP(t, x.admin, true, map[string]string{"cadastros": "pedir", "estoque": "pedir"})
	autor, _ := s.semCusto(t, "Autor sem custo")
	ag, _ := novoAgente(t, h, autor, "Agente do autor")
	antes := s.gravado(t)
	entrada := []map[string]any{{"item_id": s.item, "quantidade": "10", "custo_unit": "2,00"}}

	for _, c := range []struct {
		f    string
		args map[string]any
	}{
		{"atualizar_produto", map[string]any{"id": s.item, "campos": s.corpo(map[string]any{"custo": "22,00"})}},
		{"definir_preco_fornecedor_item", map[string]any{"produto_id": s.item, "fornecedor_id": s.forn, "preco": "2,22"}},
		{"fazer_ajuste_estoque", map[string]any{"tipo": "entrada", "itens": entrada}},
		{"registrar_perda_estoque", map[string]any{"motivo_id": s.motivoPerda(t), "itens": entrada}},
		{"reavaliar_custo_produto", map[string]any{"item_id": s.item, "loja_id": s.b.loja, "custo": "2,00", "motivo": "teste"}},
		{"reavaliar_custos_lote", map[string]any{"motivo": "teste", "itens": []map[string]any{{"item_id": s.item, "loja_id": s.b.loja, "custo": "2,00"}}}},
		{"ajustar_precos_em_massa", map[string]any{"tabela_id": s.tabela, "base": "custo", "percentual": "10"}},
	} {
		res := ag.chama(c.f, c.args)
		if !res.IsError || !strings.Contains(textoMCP(res), recusa59) {
			t.Errorf("%s: esperava a recusa antes do pedido, veio erro=%v %.300s", c.f, res.IsError, textoMCP(res))
		}
	}
	if n := totalLista(t, x.admin, "/v1/aprovacoes-mcp"); n != 0 {
		t.Errorf("nenhuma recusa pode virar pedido: %d", n)
	}
	if agora := s.gravado(t); agora != antes {
		t.Fatalf("o agente mudou o gravado: %s -> %s", antes, agora)
	}

	// Sem o custo, o pedido nasce, é aprovado e o custo gravado fica.
	res := ag.chama("atualizar_produto", map[string]any{"id": s.item, "campos": s.corpo(map[string]any{
		"precos":       []map[string]any{{"tabela_id": s.tabela, "valor": "150,00"}},
		"fornecedores": []map[string]any{{"fornecedor_id": s.forn}}})})
	pedido := pendenteDe(t, res)
	r := x.admin.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "aprovada" {
		t.Fatalf("aprovação: %s", r.Body)
	}
	if agora := s.gravado(t); agora != antes {
		t.Errorf("o pedido sem custo mudou o gravado: %s -> %s", antes, agora)
	}
}

// H1: a justificativa do agente é texto livre; quem aprova sem ver o custo não a lê, em ferramenta nenhuma.
func TestCustoOcultoPedidoJustificativaEmTodaFerramenta(t *testing.T) {
	s := montar58r2(t, "Custo Escrita Justificativa")
	x, h := s.x, s.x.h
	regrasMCP(t, x.admin, true, map[string]string{"cadastros": "pedir"})
	aprov, _ := s.semCusto(t, "Aprovador sem custo")
	ag, _ := novoAgente(t, h, x.admin, "Agente admin")
	res := ag.chama("criar_fornecedor", map[string]any{"nome": "Fornecedor do pedido", "tipo_pessoa": "PJ",
		"justificativa_pedido": "vende o café a 99,37 (hoje 83,77)"})
	rota := "/v1/aprovacoes-mcp/" + pendenteDe(t, res)
	for _, u := range []string{rota, "/v1/aprovacoes-mcp"} {
		semQuantias58(t, u, aprov.do("GET", u, nil).Body)
	}
	if p := aprov.do("GET", rota, nil).M(); p["justificativa"] != nil && p["justificativa"] != "" || p["parte_oculta"] != true {
		t.Errorf("quem não vê o custo leu a justificativa: %v parte_oculta=%v", p["justificativa"], p["parte_oculta"])
	}
	if p := x.admin.do("GET", rota, nil).M(); p["justificativa"] != "vende o café a 99,37 (hoje 83,77)" {
		t.Errorf("quem vê o custo lê a justificativa: %v", p["justificativa"])
	}
}

// precos é o que o produto tem gravado nas tabelas ativas, por id da tabela.
func (s escrita59) precos(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, p := range s.x.admin.do("GET", "/v1/produtos/"+s.item, nil).M()["precos"].([]any) {
		m := p.(map[string]any)
		out[m["tabela_id"].(string)] = m["valor"].(string)
	}
	return out
}

func (s escrita59) tabelaNova(t *testing.T, nome, loja string) string {
	t.Helper()
	r := s.x.admin.do("POST", "/v1/tabelas-preco", map[string]any{"nome": nome, "lucro_pct": "10", "lojas": []string{loja}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// F1: a tabela em que o produto não tem preço não é preenchida com o custo oculto × a margem da tabela.
func TestCustoOcultoTabelaSemPrecoNaoNasceDoCusto(t *testing.T) {
	s := montar59(t, "Custo Escrita Tabela Nova")
	r := s.x.admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	tabela := s.tabelaNova(t, "Filial", filial)
	autor, _ := s.semCusto(t, "Autor sem custo")
	rota := "/v1/produtos/" + s.item
	duas := []map[string]any{{"loja_id": s.b.loja}, {"loja_id": filial}}
	padrao := map[string]any{"tabela_id": s.tabela, "valor": "150,00"}
	fornecedores := []map[string]any{{"fornecedor_id": s.forn}}

	// a tela manda a tabela sem valor; o salvar seguinte, também
	for i, onde := range []string{"loja nova", "salvar de novo"} {
		expect(t, autor.do("PUT", rota, s.corpo(map[string]any{"lojas": duas, "fornecedores": fornecedores,
			"precos": []map[string]any{padrao, {"tabela_id": tabela}}})), 200)
		if p := s.precos(t); p[tabela] != "" || p[s.tabela] != "150.00" {
			t.Errorf("%s (%d): o preço nasceu do custo oculto: %v", onde, i, p)
		}
	}
	// preço digitado vale; tirar a loja tira o preço dela
	expect(t, autor.do("PUT", rota, s.corpo(map[string]any{"lojas": duas, "fornecedores": fornecedores,
		"precos": []map[string]any{padrao, {"tabela_id": tabela, "valor": "111,00"}}})), 200)
	if p := s.precos(t); p[tabela] != "111.00" {
		t.Errorf("preço digitado: %v", p)
	}
	expect(t, autor.do("PUT", rota, s.corpo(map[string]any{"fornecedores": fornecedores, "precos": []map[string]any{padrao}})), 200)
	if p := s.precos(t); p[tabela] != "" {
		t.Errorf("a loja saiu e o preço dela ficou: %v", p)
	}
	// Quem vê o custo continua recebendo o preço calculado: custo final 86,77 × 1,10.
	expect(t, s.x.admin.do("PUT", rota, s.corpo(map[string]any{"custo": "83,77", "despesas_acessorias": "2,00", "outras_despesas": "1,00",
		"lojas": duas, "fornecedores": fornecedores, "precos": []map[string]any{padrao}})), 200)
	if p := s.precos(t); p[tabela] != "95.45" {
		t.Errorf("quem vê o custo: %v", p)
	}
}

// F2: a margem derivada é presa no que a coluna guarda; sem isso o 500 diria onde está o custo.
func TestCustoOcultoMargemForaDoLimiteNaoDa500(t *testing.T) {
	s := montar59(t, "Custo Escrita Margem")
	autor, _ := s.semCusto(t, "Autor sem custo")
	expect(t, autor.do("PUT", "/v1/produtos/"+s.item, s.corpo(map[string]any{"fornecedores": []map[string]any{{"fornecedor_id": s.forn}},
		"precos": []map[string]any{{"tabela_id": s.tabela, "valor": "90000,00"}}})), 200)
	expect(t, autor.do("POST", "/v1/tabelas-preco/ajustar", map[string]any{"tabela_id": s.tabela, "base": "valor_atual",
		"percentual": "100000", "ids": []string{s.item}}), 200)
	if p := s.precos(t); p[s.tabela] != "90090000.00" {
		t.Errorf("preço ajustado: %v", p)
	}
}

// F3: salvar o produto não apaga o preço de tabela inativa; ela não aparece enquanto inativa e volta como estava.
func TestCustoOcultoProdutoMantemPrecoDeTabelaInativa(t *testing.T) {
	s := montar59(t, "Custo Escrita Tabela Inativa")
	tabela := s.tabelaNova(t, "Atacado", s.b.loja)
	rota := "/v1/produtos/" + s.item
	fornecedores := []map[string]any{{"fornecedor_id": s.forn}}
	padrao := map[string]any{"tabela_id": s.tabela, "valor": "150,00"}
	admin := func(precos ...map[string]any) {
		expect(t, s.x.admin.do("PUT", rota, s.corpo(map[string]any{"custo": "83,77", "fornecedores": fornecedores, "precos": precos})), 200)
	}
	admin(padrao, map[string]any{"tabela_id": tabela, "valor": "222,00"})
	ativar := func(ativo bool) {
		expect(t, s.x.admin.do("PUT", "/v1/tabelas-preco/"+tabela, map[string]any{"nome": "Atacado", "lojas": []string{s.b.loja}, "ativo": ativo}), 200)
	}
	ativar(false)
	if p := s.precos(t); p[tabela] != "" {
		t.Errorf("a tabela inativa apareceu no produto: %v", p)
	}
	autor, _ := s.semCusto(t, "Autor sem custo")
	expect(t, autor.do("PUT", rota, s.corpo(map[string]any{"fornecedores": fornecedores, "precos": []map[string]any{padrao}})), 200)
	admin(padrao)
	ativar(true)
	if p := s.precos(t); p[tabela] != "222.00" || p[s.tabela] != "150.00" {
		t.Errorf("o salvar apagou o preço da tabela inativa: %v", p)
	}
}
