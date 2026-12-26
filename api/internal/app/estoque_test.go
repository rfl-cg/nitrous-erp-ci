package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/mail"
)

// saldo devolve o estoque do produto na loja (pela lista de produtos, que é a tela de Movimentações).
func saldo(t *testing.T, c *client, loja, id string) string {
	t.Helper()
	var p map[string]any
	c.do("GET", "/v1/produtos/"+id, nil).JSON(&p)
	for _, l := range p["lojas"].([]any) {
		m := l.(map[string]any)
		if m["loja_id"] == loja {
			return decimal.RequireFromString(fmt.Sprint(m["atual"])).String()
		}
	}
	return "sem loja"
}

func fornecedor(t *testing.T, c *client, doc, nome string) string {
	t.Helper()
	r := c.do("POST", "/v1/fornecedores", clientePJ(doc, nome))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func TestEstoqueAjustesEMovimentacoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Estoque")
	b := carregarBase(t, c)

	r := c.do("POST", "/v1/produtos", produto(b, "Arroz 5 kg", nil)) // saldo inicial 8, custo final 12
	expect(t, r, 201)
	arroz := r.M()["id"].(string)
	if s := saldo(t, c, b.loja, arroz); s != "8" {
		t.Fatalf("saldo inicial: %s", s)
	}

	// ajuste de entrada e de saída
	r = c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "frete": "3,00", "observacoes": "Contagem de inventário",
		"itens": []map[string]any{{"item_id": arroz, "quantidade": "5"}}})
	expect(t, r, 201)
	aj := r.M()
	if aj["numero"].(float64) != 1 || aj["total"] != "63.00" || aj["feito_por"] != "Admin Mercado Estoque" {
		t.Fatalf("ajuste: %v", aj)
	}
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": arroz, "quantidade": "20"}}}), 201)
	if s := saldo(t, c, b.loja, arroz); s != "-7" {
		t.Fatalf("saldo depois dos ajustes (negativo é permitido por padrão): %s", s)
	}
	// validação: quantidade zero
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": arroz, "quantidade": "0"}}}), 422)

	// bloquear estoque negativo
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	if cfg["custo_compra"] != "nao_atualizar" || cfg["estoque_negativo"] != true {
		t.Fatalf("config padrão: %v", cfg)
	}
	cfg["estoque_negativo"] = false
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	r = c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": arroz, "quantidade": "1"}}})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Estoque insuficiente") {
		t.Fatalf("mensagem: %s", r.Body)
	}

	// editar o saldo pelo cadastro do produto gera movimento "Ajuste pelo cadastro"
	p := produto(b, "Arroz 5 kg", map[string]any{"lojas": []map[string]any{{"loja_id": b.loja, "minimo": "5", "maximo": "100", "atual": "10"}}})
	expect(t, c.do("PUT", "/v1/produtos/"+arroz, p), 200)
	if s := saldo(t, c, b.loja, arroz); s != "10" {
		t.Fatalf("saldo pelo cadastro: %s", s)
	}

	// histórico de movimentações e resumo
	var mov struct {
		Lojas []struct {
			Saldo string
			Itens []map[string]any
		}
		Entradas, Saidas struct{ Quantidade, Valor string }
	}
	c.do("GET", "/v1/produtos/"+arroz+"/movimentacoes", nil).JSON(&mov)
	if len(mov.Lojas) != 1 || len(mov.Lojas[0].Itens) != 4 || mov.Lojas[0].Saldo != "10" {
		t.Fatalf("movimentações: %+v", mov)
	}
	origens := []string{}
	for _, m := range mov.Lojas[0].Itens {
		origens = append(origens, m["origem"].(string))
	}
	if strings.Join(origens, ",") != "saldo_inicial,ajuste,ajuste,cadastro" || mov.Lojas[0].Itens[1]["descricao"] != "Entrada realizada manualmente: Contagem de inventário" {
		t.Fatalf("origens: %v %v", origens, mov.Lojas[0].Itens[1])
	}
	if mov.Entradas.Quantidade != "30" || mov.Saidas.Quantidade != "20" || mov.Entradas.Valor != "360.00" {
		t.Fatalf("resumo: %+v", mov)
	}

	// filtros de situação da posição de estoque
	r = c.do("POST", "/v1/produtos", produto(b, "Feijão 1 kg", map[string]any{"lojas": []map[string]any{{"loja_id": b.loja, "minimo": "5", "atual": "0"}}}))
	expect(t, r, 201)
	var pg struct{ Total int }
	c.do("GET", "/v1/produtos?situacao_estoque=sem_estoque&loja_id="+b.loja, nil).JSON(&pg)
	if pg.Total != 1 {
		t.Fatalf("sem_estoque: %d", pg.Total)
	}
	c.do("GET", "/v1/produtos?situacao_estoque=minimo_alcancado", nil).JSON(&pg)
	if pg.Total != 1 {
		t.Fatalf("minimo_alcancado: %d", pg.Total)
	}

	// lista de ajustes por período (e "último registro")
	var aps struct {
		Total    int
		UltimoEm *string `json:"ultimo_em"`
	}
	c.do("GET", "/v1/ajustes-estoque", nil).JSON(&aps)
	if aps.Total != 2 || aps.UltimoEm == nil {
		t.Fatalf("lista de ajustes: %+v", aps)
	}
	c.do("GET", "/v1/ajustes-estoque?de=2001-01-01&ate=2001-01-31", nil).JSON(&aps)
	if aps.Total != 0 || aps.UltimoEm == nil {
		t.Fatalf("período vazio deve trazer o último registro: %+v", aps)
	}
	c.do("GET", "/v1/ajustes-estoque?tipo=saida", nil).JSON(&aps)
	if aps.Total != 1 {
		t.Fatalf("filtro tipo: %+v", aps)
	}

	// zerar estoque
	r = c.do("POST", "/v1/ajustes-estoque/zerar", map[string]any{})
	expect(t, r, 201)
	if r.M()["tipo"] != "zerar" || r.M()["numero"].(float64) != 3 {
		t.Fatalf("zerar: %s", r.Body)
	}
	if s := saldo(t, c, b.loja, arroz); s != "0" {
		t.Fatalf("depois de zerar: %s", s)
	}
	expect(t, c.do("POST", "/v1/ajustes-estoque/zerar", map[string]any{}), 409)

	// numeração da loja
	var num map[string]any
	c.do("GET", "/v1/estoque/numeracao", nil).JSON(&num)
	if num["ajustes"].(float64) != 3 {
		t.Fatalf("numeração: %v", num)
	}
	num["ajustes"] = 1
	expect(t, c.do("PUT", "/v1/estoque/numeracao", num), 422)
	num["ajustes"] = 30
	expect(t, c.do("PUT", "/v1/estoque/numeracao", num), 200)
	r = c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": arroz, "quantidade": "1"}}})
	if r.M()["numero"].(float64) != 31 {
		t.Fatalf("próximo número: %s", r.Body)
	}
}

func TestTransferencias(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rede Duas Lojas")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Shopping"})
	expect(t, r, 201)
	shopping := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Detergente", nil))
	expect(t, r, 201)
	det := r.M()["id"].(string)

	expect(t, c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": b.loja, "itens": []map[string]any{{"item_id": det, "quantidade": "1"}}}), 422)
	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": shopping, "observacoes": "Reposição",
		"itens": []map[string]any{{"item_id": det, "quantidade": "3"}}})
	expect(t, r, 201)
	tr := r.M()
	if tr["numero"].(float64) != 1 || tr["total"] != "36.00" || tr["loja_destino_nome"] != "Loja Shopping" {
		t.Fatalf("transferência: %v", tr)
	}
	if saldo(t, c, b.loja, det) != "5" || saldo(t, c, shopping, det) != "3" {
		t.Fatalf("saldos: %s %s", saldo(t, c, b.loja, det), saldo(t, c, shopping, det))
	}
	var mov struct {
		Lojas []struct {
			LojaNome string `json:"loja_nome"`
			Itens    []map[string]any
		}
	}
	c.do("GET", "/v1/produtos/"+det+"/movimentacoes", nil).JSON(&mov)
	if len(mov.Lojas) != 2 {
		t.Fatalf("movimentações nas duas lojas: %+v", mov)
	}
	var lista struct{ Total int }
	c.do("GET", "/v1/transferencias?loja_destino_id="+shopping, nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("lista: %d", lista.Total)
	}
	c.do("GET", "/v1/transferencias?codigo=2", nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatalf("filtro código: %d", lista.Total)
	}
}

func TestComprasESituacoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Atacado Compras")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	r := c.do("POST", "/v1/produtos", produto(b, "Esponja", nil)) // saldo 8, custo 10 + 2
	expect(t, r, 201)
	esponja := r.M()["id"].(string)
	r = c.do("POST", "/v1/servicos", map[string]any{"nome": "Frete contratado", "valor_venda": "50", "lojas": []map[string]any{{"loja_id": b.loja}}})
	expect(t, r, 201)
	servico := r.M()["id"].(string)

	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	if len(sits) != 4 || sits[2]["nome"] != "Confirmada" || sits[2]["padrao"] != true || sits[2]["lancamento"] != "estoque_financeiro" || sits[3]["exibir_listagem"] != false {
		t.Fatalf("situações iniciais: %v", sits)
	}
	emAberto, cancelada := sits[0]["id"].(string), sits[3]["id"].(string)

	compra := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "nfe_numero": "21101", "frete": "10,00", "desconto": "10", "desconto_tipo": "percentual",
		"itens": []map[string]any{
			{"item_id": esponja, "quantidade": "24", "custo_unit": "5,00", "desconto": "4,00"},
			{"item_id": servico, "quantidade": "1", "custo_unit": "30"},
		}}
	r = c.do("POST", "/v1/compras-produtos", compra)
	expect(t, r, 201)
	cp := r.M()
	id := cp["id"].(string)
	// itens = 116 + 30 = 146; -10% = 131,40; + frete 10 = 141,40
	if cp["numero"].(float64) != 1 || cp["total_itens"] != "146.00" || cp["total"] != "141.40" || cp["estoque_lancado"] != true ||
		cp["situacao"].(map[string]any)["nome"] != "Confirmada" || len(cp["parcelas"].([]any)) != 1 {
		t.Fatalf("compra: %v", cp)
	}
	if s := saldo(t, c, b.loja, esponja); s != "32" {
		t.Fatalf("entrada da compra: %s", s)
	}
	// o produto fica vinculado ao fornecedor
	var pr map[string]any
	c.do("GET", "/v1/produtos/"+esponja, nil).JSON(&pr)
	if len(pr["fornecedores"].([]any)) != 1 {
		t.Fatalf("vínculo com fornecedor: %v", pr["fornecedores"])
	}

	// parcelas precisam fechar com o total
	compra["forma_pagamento"] = "parcelado"
	compra["parcelas"] = []map[string]any{{"vencimento": "2026-12-05", "valor": "70"}, {"vencimento": "2027-01-05", "valor": "70"}}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, compra), 422)
	compra["parcelas"] = []map[string]any{{"vencimento": "2026-12-05", "valor": "70,70"}, {"vencimento": "2027-01-05", "valor": "70,70"}}
	// edição muda a quantidade: estorna 24 e lança 20
	compra["itens"].([]map[string]any)[0]["quantidade"] = "20"
	compra["itens"].([]map[string]any)[0]["desconto"] = "0"
	compra["parcelas"] = []map[string]any{{"vencimento": "2026-12-05", "valor": "62,50"}, {"vencimento": "2027-01-05", "valor": "62,50"}}
	r = c.do("PUT", "/v1/compras-produtos/"+id, compra) // (100 + 30) * 0,9 + 10 = 127
	expect(t, r, 422)
	compra["parcelas"] = []map[string]any{{"vencimento": "2026-12-05", "valor": "63,50"}, {"vencimento": "2027-01-05", "valor": "63,50"}}
	r = c.do("PUT", "/v1/compras-produtos/"+id, compra)
	expect(t, r, 200)
	if r.M()["total"] != "127.00" || saldo(t, c, b.loja, esponja) != "28" {
		t.Fatalf("edição: %s / saldo %s", r.M()["total"], saldo(t, c, b.loja, esponja))
	}

	// trocar para Cancelada estorna e some da lista
	r = c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": cancelada})
	expect(t, r, 200)
	if r.M()["estoque_lancado"] != false || saldo(t, c, b.loja, esponja) != "8" {
		t.Fatalf("estorno: %s", saldo(t, c, b.loja, esponja))
	}
	var lista struct{ Total int }
	c.do("GET", "/v1/compras-produtos", nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatalf("cancelada deveria sumir da lista: %d", lista.Total)
	}
	c.do("GET", "/v1/compras-produtos?situacao_id="+cancelada, nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("filtrando pela situação: %d", lista.Total)
	}

	// situação que trava a edição
	r = c.do("POST", "/v1/situacoes-compra", map[string]any{"nome": "Conferida", "cor": "azul", "lancamento": "estoque", "permite_edicao": false})
	expect(t, r, 201)
	conferida := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/situacoes-compra", map[string]any{"nome": "Conferida", "cor": "azul", "lancamento": "nao"}), 422)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": conferida}), 200)
	if saldo(t, c, b.loja, esponja) != "28" {
		t.Fatal("situação que lança só estoque deveria dar entrada")
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, compra), 409)
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{id}}), 409)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": emAberto}), 200)
	if saldo(t, c, b.loja, esponja) != "8" {
		t.Fatal("voltar para Em aberto deveria estornar")
	}
	// situação em uso / padrão não podem ser excluídas
	expect(t, c.do("DELETE", "/v1/situacoes-compra/"+emAberto, nil), 409)
	expect(t, c.do("DELETE", "/v1/situacoes-compra/"+sits[2]["id"].(string), nil), 409)
	// ordem
	var ord []map[string]any
	c.do("PUT", "/v1/situacoes-compra/ordem", map[string]any{"ids": []string{conferida, emAberto}}).JSON(&ord)
	if ord[0]["nome"] != "Conferida" {
		t.Fatalf("ordem: %v", ord)
	}

	// custo pela última compra
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["custo_compra"] = "ultimo"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	r = c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-06", "numero": 500,
		"itens": []map[string]any{{"item_id": esponja, "quantidade": "10", "custo_unit": "7,50"}}})
	expect(t, r, 201)
	if r.M()["numero"].(float64) != 500 {
		t.Fatalf("número informado: %v", r.M()["numero"])
	}
	c.do("GET", "/v1/produtos/"+esponja, nil).JSON(&pr)
	if pr["custo"] != "7.50" && pr["custo"] != "7.5000" {
		t.Fatalf("custo atualizado: %v", pr["custo"])
	}
	expect(t, c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-06", "numero": 500,
		"itens": []map[string]any{{"item_id": esponja, "quantidade": "1", "custo_unit": "1"}}}), 422)
	r = c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-06", "itens": []map[string]any{{"item_id": esponja, "quantidade": "1", "custo_unit": "1"}}})
	if r.M()["numero"].(float64) != 501 {
		t.Fatalf("depois do nº 500 vem o 501: %v", r.M()["numero"])
	}
	novo := r.M()["id"].(string)
	// excluir estorna
	antes := saldo(t, c, b.loja, esponja)
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{novo}}), 200)
	if antes != "19" || saldo(t, c, b.loja, esponja) != "18" {
		t.Fatalf("excluir deveria estornar: %s → %s", antes, saldo(t, c, b.loja, esponja))
	}
	expect(t, c.do("GET", "/v1/compras-produtos/"+novo, nil), 404)
	// compra de serviço não mexe no estoque e aparece só na lista de serviços
	r = c.do("POST", "/v1/compras-servicos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-06", "itens": []map[string]any{{"item_id": servico, "quantidade": "1", "custo_unit": "200"}}})
	expect(t, r, 201)
	expect(t, c.do("GET", "/v1/compras-produtos/"+r.M()["id"].(string), nil), 404)
	var ev []map[string]any
	c.do("GET", "/v1/compras-produtos/"+id+"/eventos", nil).JSON(&ev)
	if len(ev) < 4 {
		t.Fatalf("eventos: %d", len(ev))
	}
}

func TestCotacoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Cotação")
	b := carregarBase(t, c)
	f1 := fornecedor(t, c, "04221987000125", "Espumil")
	f2 := fornecedor(t, c, "11222333000181", "Arco Verde")
	var ids []string
	for _, n := range []string{"Lava-louças", "Amaciante"} {
		r := c.do("POST", "/v1/produtos", produto(b, n, nil))
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	r := c.do("POST", "/v1/cotacoes", map[string]any{"data": "2026-11-05", "prazo": "2026-11-12", "obs_fornecedor": "Entregar pela manhã",
		"fornecedores": []map[string]any{{"fornecedor_id": f1, "email": "vendas@espumil.test"}, {"fornecedor_id": f2, "email": "compras@arcoverde.test"}},
		"itens":        []map[string]any{{"item_id": ids[0], "quantidade": "40"}, {"item_id": ids[1], "quantidade": "25", "detalhes": "Azul"}}})
	expect(t, r, 201)
	cot := r.M()
	id := cot["id"].(string)
	if cot["numero"].(float64) != 1 || cot["situacao"] != "rascunho" {
		t.Fatalf("cotação: %v", cot)
	}

	r = c.do("POST", "/v1/cotacoes/"+id+"/enviar", map[string]any{})
	expect(t, r, 200)
	if r.M()["enviados"].(float64) != 2 {
		t.Fatalf("envio: %s", r.Body)
	}
	msgs := h.app.Mail.(*mail.Memoria).Todas()
	if len(msgs) != 2 || msgs[0].Assunto != "Cotação de preços nº 1" || !strings.Contains(msgs[0].Corpo, "/cotacao/") {
		t.Fatalf("e-mails: %+v", msgs)
	}

	// fornecedor responde pelo link, sem login
	var completa struct {
		Fornecedores []struct {
			FornecedorID string `json:"fornecedor_id"`
			Link         string
		}
		Itens []struct{ ID string }
	}
	c.do("GET", "/v1/cotacoes/"+id, nil).JSON(&completa)
	tokens := map[string]string{}
	for _, f := range completa.Fornecedores {
		tokens[f.FornecedorID] = f.Link[strings.LastIndex(f.Link, "/")+1:]
	}
	anon := h.anon()
	r = anon.do("GET", "/v1/publico/cotacoes/"+tokens[f1], nil)
	expect(t, r, 200)
	if r.M()["empresa"] != "Mercado Cotação" || r.M()["observacoes"] != "Entregar pela manhã" || len(r.M()["itens"].([]any)) != 2 {
		t.Fatalf("página pública: %s", r.Body)
	}
	expect(t, anon.do("GET", "/v1/publico/cotacoes/token-invalido", nil), 404)
	expect(t, anon.do("PUT", "/v1/publico/cotacoes/"+tokens[f1], map[string]any{"itens": []map[string]any{}}), 422)
	expect(t, anon.do("PUT", "/v1/publico/cotacoes/"+tokens[f1], map[string]any{"frete": "0", "prazo_entrega": "2026-11-10",
		"itens": []map[string]any{{"id": completa.Itens[0].ID, "valor_unit": "23,90"}, {"id": completa.Itens[1].ID, "valor_unit": "84,00"}}}), 200)
	expect(t, anon.do("PUT", "/v1/publico/cotacoes/"+tokens[f2], map[string]any{"frete": "120",
		"itens": []map[string]any{{"id": completa.Itens[0].ID, "valor_unit": "24,40"}, {"id": completa.Itens[1].ID, "valor_unit": "81,50"}}}), 200)

	var cmp struct {
		Situacao     string
		Respostas    int
		Fornecedores []struct {
			FornecedorID string `json:"fornecedor_id"`
			Total        string
		}
		Itens []struct {
			Melhor *string `json:"melhor_fornecedor_id"`
		}
	}
	c.do("GET", "/v1/cotacoes/"+id, nil).JSON(&cmp)
	if cmp.Situacao != "respondida" || cmp.Respostas != 2 || *cmp.Itens[0].Melhor != f1 || *cmp.Itens[1].Melhor != f2 {
		t.Fatalf("comparativo: %+v", cmp)
	}
	totais := map[string]string{}
	for _, f := range cmp.Fornecedores {
		totais[f.FornecedorID] = f.Total
	}
	if totais[f1] != "3056.00" || totais[f2] != "3133.50" { // 40×23,90 + 25×84 ; 40×24,40 + 25×81,50 + 120
		t.Fatalf("totais: %v", totais)
	}
	var lista struct{ Total int }
	c.do("GET", "/v1/cotacoes?respondido=sim", nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("filtro respondido: %d", lista.Total)
	}

	// melhor preço de cada item: uma compra por fornecedor, sem lançar estoque
	r = c.do("POST", "/v1/cotacoes/"+id+"/gerar-compras", map[string]any{"modo": "melhor_preco"})
	expect(t, r, 201)
	geradas := r.M()["compras"].([]any)
	if len(geradas) != 2 {
		t.Fatalf("compras geradas: %s", r.Body)
	}
	for _, g := range geradas {
		if g.(map[string]any)["situacao"].(map[string]any)["nome"] != "Em aberto" {
			t.Fatalf("compra gerada deveria ficar Em aberto: %v", g)
		}
	}
	if saldo(t, c, b.loja, ids[0]) != "8" {
		t.Fatal("compra gerada não pode lançar estoque antes de confirmar")
	}
	c.do("GET", "/v1/cotacoes/"+id, nil).JSON(&cmp)
	if cmp.Situacao != "compra_gerada" {
		t.Fatalf("situação: %s", cmp.Situacao)
	}
	// depois de virar compra, não muda mais nem aceita resposta
	expect(t, c.do("PUT", "/v1/cotacoes/"+id, map[string]any{"data": "2026-11-05", "fornecedores": []map[string]any{{"fornecedor_id": f1, "email": "a@b.test"}},
		"itens": []map[string]any{{"item_id": ids[0], "quantidade": "1"}}}), 409)
	expect(t, anon.do("PUT", "/v1/publico/cotacoes/"+tokens[f1], map[string]any{"itens": []map[string]any{{"id": completa.Itens[0].ID, "valor_unit": "1"}}}), 409)
	expect(t, c.do("POST", "/v1/cotacoes/"+id+"/gerar-compras", map[string]any{"modo": "fornecedor", "fornecedor_id": f1}), 409)
}

const nfeTeste = `<?xml version="1.0" encoding="UTF-8"?>
<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe29261104221987000125550010000211011000211016" versao="4.00">
<ide><nNF>21101</nNF><dhEmi>2026-11-05T10:00:00-03:00</dhEmi></ide>
<emit><CNPJ>04221987000125</CNPJ><xNome>JFM INDUSTRIA E COMERCIO LTDA</xNome><xFant>ESPUMIL</xFant><IE>203887769</IE></emit>
<det nItem="1"><prod><cProd>ESP-60</cProd><cEAN>SEM GTIN</cEAN><xProd>ESPONJA MULTIUSO FARDO C/60</xProd><NCM>39249000</NCM><uCom>FD</uCom><qCom>10.0000</qCom><vUnCom>25.0000</vUnCom><vProd>250.00</vProd><vFrete>10.00</vFrete><vDesc>5.00</vDesc></prod>
<imposto><IPI><IPITrib><vIPI>15.00</vIPI></IPITrib></IPI></imposto></det>
<det nItem="2"><prod><cProd>XYZ</cProd><cEAN>7896000000019</cEAN><xProd>PRODUTO NOVO</xProd><NCM>22021000</NCM><uCom>UN</uCom><qCom>2</qCom><vUnCom>3.00</vUnCom><vProd>6.00</vProd></prod><imposto></imposto></det>
<total><ICMSTot><vFrete>10.00</vFrete><vDesc>5.00</vDesc><vNF>276.00</vNF></ICMSTot></total>
<cobr><dup><nDup>001</nDup><dVenc>2026-12-05</dVenc><vDup>276.00</vDup></dup></cobr>
</infNFe></NFe></nfeProc>`

func TestLerXMLDaNFe(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado XML")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	r := c.do("POST", "/v1/produtos", produto(b, "Esponja multiuso fardo c/60", nil))
	expect(t, r, 201)
	esp := r.M()["id"].(string)

	r = c.upload("/v1/compras/xml", "nota.xml", []byte(nfeTeste))
	expect(t, r, 200)
	x := r.M()
	itens := x["itens"].([]any)
	i0 := itens[0].(map[string]any)
	if x["nfe_numero"] != "21101" || x["data_emissao"] != "2026-11-05" || x["fornecedor"].(map[string]any)["id"] != forn ||
		i0["item_id"] != esp || i0["custo_unit"] != "25" || itens[1].(map[string]any)["item_id"] != nil || len(x["parcelas"].([]any)) != 1 {
		t.Fatalf("leitura do XML: %s", r.Body)
	}
	if v, ok := x["verificacao_xml"].(map[string]any); !ok || v["status"] != "sem_assinatura" || x["comprovante_xml"] == "" {
		t.Fatalf("verificação do XML na prévia: %s", r.Body)
	}
	compra := map[string]any{
		"fornecedor_id": forn, "data_emissao": x["data_emissao"], "nfe_numero": x["nfe_numero"], "nfe_chave": x["nfe_chave"],
		"comprovante_xml": x["comprovante_xml"], "itens": []map[string]any{{"item_id": esp, "quantidade": "2", "custo_unit": "25"}},
	}
	r = c.do("POST", "/v1/compras-produtos", compra)
	expect(t, r, 201)
	if v, ok := r.M()["verificacao_xml"].(map[string]any); !ok || v["status"] != "sem_assinatura" {
		t.Fatalf("verificação gravada na compra: %s", r.Body)
	}
	compra["nfe_chave"] = strings.Repeat("9", 44)
	r = c.do("POST", "/v1/compras-produtos", compra)
	expect(t, r, 201)
	if r.M()["verificacao_xml"] != nil {
		t.Fatalf("comprovante de outra chave aceito: %s", r.Body)
	}
	// com as configurações de custo ligadas: (250 + 10 frete - 5 desc + 15 IPI) / 10 = 27
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["xml_frete"], cfg["xml_desconto"], cfg["xml_impostos"] = true, true, true
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	r = c.upload("/v1/compras/xml", "nota.xml", []byte(nfeTeste))
	if v := r.M()["itens"].([]any)[0].(map[string]any)["custo_unit"]; v != "27" {
		t.Fatalf("custo com frete/desconto/IPI: %v", v)
	}
	expect(t, c.upload("/v1/compras/xml", "x.xml", []byte("<html></html>")), 422)
	// DUP-94: XML acima de 5 MB dá a mensagem do tamanho (antes a API cortava em 5 MB e respondia «XML inválido»).
	r = c.upload("/v1/compras/xml", "grande.xml", []byte(nfeTeste+strings.Repeat(" ", 5<<20)))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "O XML passa de 5 MB.") {
		t.Fatalf("XML grande: %s", r.Body)
	}

	// Uma NF-e com outra NF-e aninhada: a prévia usa o infNFe filho direto da raiz (o que a
	// verificação avalia), nunca o aninhado, e a verificação recusa a estrutura.
	nfe := strings.TrimSuffix(strings.SplitN(nfeTeste, "<NFe>", 2)[1], "</nfeProc>")
	aninhada := `<NFe xmlns="http://www.portalfiscal.inf.br/nfe">` + strings.Replace(nfe, "</infNFe></NFe>",
		`</infNFe><NFe><infNFe Id="NFe29261104221987000125550010000999991000999990"><ide><nNF>99999</nNF></ide><emit><CNPJ>04221987000125</CNPJ></emit></infNFe></NFe></NFe>`, 1)
	r = c.upload("/v1/compras/xml", "aninhada.xml", []byte(aninhada))
	expect(t, r, 200)
	if v, ok := r.M()["verificacao_xml"].(map[string]any); r.M()["nfe_numero"] != "21101" || !ok || v["status"] != "invalida" {
		t.Fatalf("NF-e aninhada: %s", r.Body)
	}

	// MCP: a mesma prévia, com a verificação, sem gravar.
	// Só leitura não importa compras.
	ls := h.sessaoMCP(t, c)
	if res, err := ls.CallTool(context.Background(), &mcp.CallToolParams{Name: "ler_xml_compra", Arguments: map[string]any{"xml": nfeTeste}}); err != nil || !res.IsError {
		t.Fatalf("ler_xml_compra sem mcp:write: %v %+v", err, res)
	}
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "ler_xml_compra", Arguments: map[string]any{"xml": nfeTeste}})
	if err != nil || res.IsError {
		t.Fatalf("ler_xml_compra: %v %+v", err, res)
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, `"nfe_numero":"21101"`) || !strings.Contains(txt, `"status":"sem_assinatura"`) {
		t.Fatalf("ler_xml_compra: %s", txt)
	}
	res, err = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "ler_xml_compra", Arguments: map[string]any{"xml": aninhada}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"status":"invalida"`) {
		t.Fatalf("ler_xml_compra aninhada: %v %+v", err, res)
	}
	res, err = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "ler_xml_compra", Arguments: map[string]any{"xml": strings.Repeat(" ", 3<<20+1)}})
	if err != nil || !res.IsError {
		t.Fatalf("ler_xml_compra acima do limite deveria falhar: %v %+v", err, res)
	}
}

func TestIsolamentoEstoque(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Estoque A")
	bcli, _ := h.empresa("Estoque B")
	ba := carregarBase(t, a)
	bb := carregarBase(t, bcli)
	fa := fornecedor(t, a, "04221987000125", "Fornecedor A")
	r := a.do("POST", "/v1/produtos", produto(ba, "Produto A", nil))
	pa := r.M()["id"].(string)
	r = a.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": fa, "data_emissao": "2026-11-05", "itens": []map[string]any{{"item_id": pa, "quantidade": "1", "custo_unit": "1"}}})
	expect(t, r, 201)
	compraA := r.M()["id"].(string)

	var lista struct{ Total int }
	bcli.do("GET", "/v1/compras-produtos", nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatal("B viu compras da A")
	}
	expect(t, bcli.do("GET", "/v1/compras-produtos/"+compraA, nil), 404)
	expect(t, bcli.do("GET", "/v1/produtos/"+pa+"/movimentacoes", nil), 404)
	// B não usa fornecedor nem produto da A
	r = bcli.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": fa, "data_emissao": "2026-11-05", "itens": []map[string]any{{"item_id": pa, "quantidade": "1", "custo_unit": "1"}}})
	expect(t, r, 422)
	expect(t, bcli.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": pa, "quantidade": "1"}}}), 422)
	expect(t, bcli.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": ba.loja, "loja_destino_id": bb.loja, "itens": []map[string]any{{"item_id": pa, "quantidade": "1"}}}), 422)

	// no banco: uma movimentação da B não pode apontar para item da A
	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Estoque B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO estoque_movimentos (id, tenant_id, loja_id, item_id, tipo, quantidade, saldo_apos, origem) VALUES (gen_random_uuid(), $1, $2, $3, 'entrada', 1, 1, 'ajuste')`, tenantB, bb.loja, pa)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"estoque_movimentos", "estoque_ajustes", "estoque_ajuste_itens", "transferencias", "transferencia_itens", "centros_custo", "situacoes_compra",
		"cotacoes", "cotacao_itens", "cotacao_fornecedores", "cotacao_respostas", "compras", "compra_itens", "compra_parcelas", "modelos_email", "estoque_config", "contagens", "contagem_leituras", "contagem_itens", "compra_envios"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPEstoque(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja MCP Estoque")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Café 500 g", nil))
	cafe := r.M()["id"].(string)
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "fazer_ajuste_estoque", Arguments: map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": cafe, "quantidade": "2"}}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"numero":1`) {
		t.Fatalf("fazer_ajuste_estoque: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "ver_movimentacoes_produto", Arguments: map[string]any{"produto_id": cafe}})
	if res.IsError || !strings.Contains(textoMCP(res), `"saldo":"10"`) {
		t.Fatalf("ver_movimentacoes_produto: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "opcoes_de_estoque", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), "Confirmada") {
		t.Fatalf("opcoes_de_estoque: %s", textoMCP(res))
	}
	if saldo(t, c, b.loja, cafe) != "10" {
		t.Fatal("ajuste pelo agente não entrou")
	}
}
