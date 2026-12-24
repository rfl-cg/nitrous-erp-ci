package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type finBase struct {
	conta, conta2 string
	boleto, din   string // formas
	despesa       string // 1.1.1 Aluguel
	despesa2      string // 1.1.2
	receita       string // 2.1.1 Vendas de produtos
	centro        string
}

func lista(t *testing.T, c *client, path string) []map[string]any {
	t.Helper()
	var l []map[string]any
	r := c.do("GET", path, nil)
	expect(t, r, 200)
	r.JSON(&l)
	return l
}

func montarFin(t *testing.T, c *client) finBase {
	t.Helper()
	var b finBase
	var contas struct{ Items []map[string]any }
	c.do("GET", "/v1/financeiro/contas-bancarias", nil).JSON(&contas)
	b.conta = contas.Items[0]["id"].(string)
	r := c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Banco Teste PJ", "banco": "Banco Teste", "saldo_inicial": "1000,00"})
	expect(t, r, 201)
	b.conta2 = r.M()["id"].(string)
	for _, f := range lista(t, c, "/v1/financeiro/formas-pagamento") {
		switch f["tipo"] {
		case "boleto":
			b.boleto = f["id"].(string)
		case "dinheiro":
			b.din = f["id"].(string)
		}
	}
	for _, p := range lista(t, c, "/v1/financeiro/plano-contas") {
		switch p["codigo"] {
		case "1.1.1":
			b.despesa = p["id"].(string)
		case "1.1.2":
			b.despesa2 = p["id"].(string)
		case "2.1.1":
			b.receita = p["id"].(string)
		}
	}
	r = c.do("POST", "/v1/centros-custo", map[string]any{"nome": "Loja principal"})
	expect(t, r, 201)
	b.centro = r.M()["id"].(string)
	return b
}

// contaNaLoja cria uma conta bancária na loja ativa de c: o lançamento só aceita conta disponível na loja ativa.
func contaNaLoja(t *testing.T, c *client, nome string) string {
	t.Helper()
	r := c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": nome, "banco": "Banco Teste", "saldo_inicial": "0,00"})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (b finBase) pagar(extra map[string]any) map[string]any {
	m := map[string]any{"descricao": "Aluguel", "competencia": "2026-11-01", "vencimento": "2026-12-10", "valor": "1.000,00", "plano_conta_id": b.despesa,
		"forma_pagamento_id": b.boleto, "conta_bancaria_id": b.conta}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func (b finBase) receber(extra map[string]any) map[string]any {
	m := map[string]any{"descricao": "Venda a prazo", "competencia": "2026-11-01", "vencimento": "2026-12-10", "valor": "500,00", "plano_conta_id": b.receita,
		"forma_pagamento_id": b.boleto, "conta_bancaria_id": b.conta}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func contaSaldo(t *testing.T, c *client, id string) string {
	t.Helper()
	var m map[string]any
	c.do("GET", "/v1/financeiro/contas-bancarias/"+id, nil).JSON(&m)
	return m["saldo"].(string)
}

func TestFinanceiroBase(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Base")

	// seed por empresa
	planos := lista(t, c, "/v1/financeiro/plano-contas")
	niveis := map[float64]int{}
	for _, p := range planos {
		niveis[p["nivel"].(float64)]++
	}
	// N-04: a semente do pró-labore cria o grupo «Despesas com pessoal» (nível 2), que o plano de fábrica não tinha.
	if niveis[1] != 2 || niveis[2] != 9 || niveis[3] < 30 {
		t.Fatalf("plano de contas de fábrica: %v", niveis)
	}
	cats := lista(t, c, "/v1/financeiro/categorias-dre")
	grupos, padroes := 0, 0
	for _, x := range cats {
		if x["parent_id"] == nil {
			grupos++
		}
		if x["padrao"] != "" {
			padroes++
		}
	}
	// N-04: pró-labore e o subtotal depois do lucro operacional são dois grupos novos da DRE.
	if grupos != 13 || padroes != 6 {
		t.Fatalf("categorias DRE: %d grupos, %d padrão", grupos, padroes)
	}
	sits := lista(t, c, "/v1/financeiro/situacoes")
	if len(sits) != 2 || sits[0]["nome"] != "Em aberto" || sits[1]["quitado"] != true {
		t.Fatalf("situações: %v", sits)
	}
	if mods := lista(t, c, "/v1/financeiro/modelos-email"); len(mods) != 3 {
		t.Fatalf("modelos: %v", mods)
	}
	// os modelos de Estoque continuam só com os dois deles
	if mods := lista(t, c, "/v1/modelos-email"); len(mods) != 2 || mods[0]["modelo"] == "boleto" {
		t.Fatalf("modelos do estoque misturaram: %v", mods)
	}

	// nova conta no plano: o código sai da conta mãe
	var mae string
	for _, p := range planos {
		if p["codigo"] == "1.2" {
			mae = p["id"].(string)
		}
	}
	r := c.do("POST", "/v1/financeiro/plano-contas", map[string]any{"conta_mae_id": mae, "nome": "Embalagens"})
	expect(t, r, 201)
	if r.M()["codigo"] != "1.2.5" || r.M()["movimentacao"] != "pagamento" {
		t.Fatalf("nova conta: %v", r.M())
	}
	novaConta := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/plano-contas", map[string]any{"nome": "Sem mãe"}), 422)
	// conta de fábrica não se exclui; a nova sim
	for _, p := range planos {
		if p["codigo"] == "2.1.1" { // conta usada pelo sistema para lançar sozinho
			expect(t, c.do("DELETE", "/v1/financeiro/plano-contas/"+p["id"].(string), nil), 409)
		}
	}
	expect(t, c.do("DELETE", "/v1/financeiro/plano-contas/"+novaConta, nil), 204)

	// categoria da DRE: despesa só recebe contas de pagamento; uma conta só fica em uma categoria
	b := montarFin(t, c)
	r = c.do("POST", "/v1/financeiro/categorias-dre", map[string]any{"nome": "Despesas de marketing", "tipo": "despesa", "conta_ids": []string{b.receita}})
	expect(t, r, 422)
	var grupoDespesas string
	for _, x := range cats {
		if x["nome"] == "Despesas operacionais" && x["parent_id"] == nil {
			grupoDespesas = x["id"].(string)
		}
	}
	r = c.do("POST", "/v1/financeiro/categorias-dre", map[string]any{"nome": "Despesas de marketing", "tipo": "despesa", "parent_id": grupoDespesas, "conta_ids": []string{b.despesa}})
	expect(t, r, 201)
	cat := r.M()
	if len(cat["contas"].([]any)) != 1 {
		t.Fatalf("contas da categoria: %v", cat)
	}
	for _, p := range lista(t, c, "/v1/financeiro/plano-contas") {
		if p["id"] == b.despesa && p["categoria_dre"] != "Despesas de marketing" {
			t.Fatalf("a conta devia ter mudado de categoria: %v", p)
		}
	}
	expect(t, c.do("DELETE", "/v1/financeiro/categorias-dre/"+cat["id"].(string), nil), 409) // tem conta ligada
	for _, x := range cats {
		if x["padrao"] == "custo_produtos" {
			expect(t, c.do("DELETE", "/v1/financeiro/categorias-dre/"+x["id"].(string), nil), 409)
		}
	}
	// totalizador não recebe conta
	expect(t, c.do("POST", "/v1/financeiro/categorias-dre", map[string]any{"nome": "Total x", "tipo": "totalizador", "conta_ids": []string{b.despesa}}), 422)

	// contas bancárias: Pix validado, saldo inicial e lojas
	expect(t, c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Inter", "pix_tipo": "cpf", "pix_chave": "123"}), 422)
	r = c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Inter", "pix_tipo": "cnpj", "pix_chave": "42.407.426/0001-04", "regra_descricao": true})
	expect(t, r, 201)
	if r.M()["regra_descricao"] != true || r.M()["regra_exata"] != true || len(r.M()["loja_ids"].([]any)) != 1 {
		t.Fatalf("conta: %v", r.M())
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Inter"}), 422) // nome repetido
	if contaSaldo(t, c, b.conta2) != "1000.00" {
		t.Fatal("saldo inicial da conta")
	}

	// formas de pagamento: modalidade obrigatória, preserva as do seed e a API antiga continua valendo
	expect(t, c.do("POST", "/v1/financeiro/formas-pagamento", map[string]any{"nome": "Sem modalidade"}), 422)
	expect(t, c.do("POST", "/v1/financeiro/formas-pagamento", map[string]any{"nome": "Vale", "tipo": "vale"}), 422)
	expect(t, c.do("POST", "/v1/financeiro/formas-pagamento", map[string]any{"nome": "Carnê", "tipo": "pix", "emite_boleto": true}), 422)
	r = c.do("POST", "/v1/financeiro/formas-pagamento", map[string]any{"nome": "Cartão Visa", "tipo": "cartao_credito", "conta_bancaria_id": b.conta2, "disponivel_em": "receber",
		"max_parcelas": 6, "taxa_operadora": "2,99", "taxa_banco": "0,50", "juros_mora_pct": "1"})
	expect(t, r, 201)
	fm := r.M()
	if fm["max_parcelas"].(float64) != 6 || fm["taxa_operadora"] != "2.99" || fm["conta_bancaria_nome"] != "Banco Teste PJ" || fm["intervalo_dias"].(float64) != 30 {
		t.Fatalf("forma: %v", fm)
	}
	var antigas []map[string]any
	c.do("GET", "/v1/formas-pagamento", nil).JSON(&antigas)
	achou := false
	for _, f := range antigas {
		if f["nome"] == "Cartão Visa" && f["tipo"] == "cartao_credito" {
			achou = true
		}
	}
	if !achou {
		t.Fatal("a API de formas das Vendas deixou de ver a forma nova")
	}
	// editar pela API antiga não apaga o que é do Financeiro
	expect(t, c.do("PUT", "/v1/formas-pagamento/"+fm["id"].(string), map[string]any{"nome": "Cartão Visa", "tipo": "cartao_credito"}), 200)
	for _, f := range lista(t, c, "/v1/financeiro/formas-pagamento") {
		if f["id"] == fm["id"] && f["max_parcelas"].(float64) != 6 {
			t.Fatalf("a API antiga zerou os campos novos: %v", f)
		}
	}

	// situações: a de fábrica não se exclui nem muda o que confirma
	r = c.do("POST", "/v1/financeiro/situacoes", map[string]any{"nome": "Negociando", "cor": "amarelo"})
	expect(t, r, 201)
	if r.M()["quitado"] != false || r.M()["padrao"] != false {
		t.Fatalf("situação: %v", r.M())
	}
	expect(t, c.do("DELETE", "/v1/financeiro/situacoes/"+sits[0]["id"].(string), nil), 409)
	expect(t, c.do("PUT", "/v1/financeiro/situacoes/"+sits[0]["id"].(string), map[string]any{"nome": "Em aberto", "cor": "roxo", "quitado": true, "padrao": true}), 422)
	expect(t, c.do("DELETE", "/v1/financeiro/situacoes/"+r.M()["id"].(string), nil), 204)

	// tabela de rateio: a soma fecha em 100%
	itens := func(a, b2 string) []map[string]any {
		return []map[string]any{{"plano_conta_id": b.despesa, "percentual": a}, {"plano_conta_id": b.despesa2, "percentual": b2, "centro_custo_id": b.centro}}
	}
	expect(t, c.do("POST", "/v1/financeiro/tabelas-rateio", map[string]any{"nome": "Divisão 60/30", "disponivel_em": "pagar", "itens": itens("60", "30")}), 422)
	expect(t, c.do("POST", "/v1/financeiro/tabelas-rateio", map[string]any{"nome": "Recebimento", "disponivel_em": "receber", "itens": itens("60", "40")}), 422) // contas de pagamento
	r = c.do("POST", "/v1/financeiro/tabelas-rateio", map[string]any{"nome": "Divisão 60/40", "disponivel_em": "pagar", "itens": itens("60", "40")})
	expect(t, r, 201)
	if len(r.M()["itens"].([]any)) != 2 {
		t.Fatalf("tabela: %v", r.M())
	}

	// configurações e numeração
	expect(t, c.do("PUT", "/v1/financeiro/configuracoes", map[string]any{"texto_fatura": "Pague em dia."}), 200)
	var cfg map[string]any
	c.do("GET", "/v1/financeiro/configuracoes", nil).JSON(&cfg)
	if cfg["texto_fatura"] != "Pague em dia." {
		t.Fatalf("config: %v", cfg)
	}
	expect(t, c.do("PUT", "/v1/financeiro/numeracao", map[string]any{"lancamentos": 99}), 200)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil))
	expect(t, r, 201)
	if r.M()["numero"].(float64) != 100 {
		t.Fatalf("a numeração devia continuar do 99: %v", r.M()["numero"])
	}
	expect(t, c.do("PUT", "/v1/financeiro/numeracao", map[string]any{"lancamentos": 5}), 422) // não volta para trás

	// campo extra do lançamento
	r = c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "lancamento", "nome": "Contrato", "tipo": "texto"})
	expect(t, r, 201)
	extra := r.M()["id"].(string)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"campos_extras": map[string]any{extra: "CT-77"}}))
	expect(t, r, 201)
	if r.M()["campos_extras"].(map[string]any)[extra] != "CT-77" {
		t.Fatalf("campo extra: %v", r.M()["campos_extras"])
	}
	l := c.do("GET", "/v1/financeiro/contas-a-pagar?campo_extra="+extra+"&valor_extra=CT-7", nil).M()
	if l["total"].(float64) != 1 {
		t.Fatalf("filtro por campo extra: %v", l["total"])
	}
}

func TestLancamentoBaixaParcial(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Baixa")
	b := montarFin(t, c)
	forn := fornecedor(t, c, "42407426000104", "Fornecedor Luz")

	// vencimento a partir de hoje: o padrão do helper (2026-12-10) já passou e a conta nasceria «atrasado», não «em_aberto»
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"pessoa_id": forn, "desconto": "10,00", "juros": "5,00", "centro_custo_id": b.centro, "vencimento": diaRelogio(10)}))
	expect(t, r, 201)
	l := r.M()
	id := l["id"].(string)
	if l["numero"].(float64) != 1 || l["valor"] != "995.00" || l["valor_base"] != "1000.00" || l["saldo"] != "995.00" || l["status"] != "em_aberto" || l["situacao_nome"] != "Em aberto" || l["entidade_tipo"] != "fornecedor" {
		t.Fatalf("lançamento: %v", l)
	}
	// o contas a receber não enxerga o lançamento a pagar
	expect(t, c.do("GET", "/v1/financeiro/contas-a-receber/"+id, nil), 404)

	// baixa parcial: o saldo continua em aberto no mesmo lançamento
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/baixas", map[string]any{"data": "2026-12-01", "valor": "400,00", "tarifa": "2,00", "observacao": "Primeira parte"})
	expect(t, r, 200)
	l = r.M()
	if l["status"] != "parcial" && l["status"] != "atrasado" {
		t.Fatalf("status depois da parcial: %v", l["status"])
	}
	if l["valor_pago"] != "400.00" || l["saldo"] != "595.00" || l["situacao_nome"] != "Em aberto" || l["data_baixa"] != "2026-12-01" || len(l["baixas"].([]any)) != 1 {
		t.Fatalf("baixa parcial: %v", l)
	}
	// 0 inicial - 400 - tarifa 2
	if s := contaSaldo(t, c, b.conta); s != "-402.00" {
		t.Fatalf("saldo da conta depois da parcial: %s", s)
	}
	// passou do saldo
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/baixas", map[string]any{"valor": "595,01"}), 422)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/baixas", map[string]any{"valor": "0"}), 422)
	// editar para um total abaixo do já baixado não pode
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, b.pagar(map[string]any{"valor": "300,00"})), 422)

	// baixa do saldo restante, com juros e multa
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/baixas", map[string]any{"data": "2026-12-05", "juros": "3,00", "multa": "2,00"})
	expect(t, r, 200)
	l = r.M()
	if l["status"] != "confirmado" || l["saldo"] != "0.00" || l["valor_pago"] != "995.00" || l["situacao_nome"] != "Confirmado" || l["data_baixa"] != "2026-12-05" || len(l["baixas"].([]any)) != 2 {
		t.Fatalf("baixa total: %v", l)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/baixas", map[string]any{}), 409) // já quitado
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/cancelar", nil), 409)            // tem baixa
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/excluir", map[string]any{"ids": []string{id}}), 409)
	// 0 - 402 (primeira) - 595 - 5 (juros+multa)
	if s := contaSaldo(t, c, b.conta); s != "-1002.00" {
		t.Fatalf("saldo da conta depois da total: %s", s)
	}

	// estornar só a última baixa: volta a ser parcial
	baixas := l["baixas"].([]any)
	ultima := baixas[1].(map[string]any)["id"].(string)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/cancelar-confirmacao", map[string]any{"baixa_id": ultima})
	expect(t, r, 200)
	l = r.M()
	if l["valor_pago"] != "400.00" || l["saldo"] != "595.00" || l["situacao_nome"] != "Em aberto" || l["data_baixa"] != "2026-12-01" {
		t.Fatalf("estorno de uma baixa: %v", l)
	}
	if !l["baixas"].([]any)[1].(map[string]any)["estornada"].(bool) {
		t.Fatal("a baixa estornada fica no histórico")
	}
	if s := contaSaldo(t, c, b.conta); s != "-402.00" {
		t.Fatalf("o estorno devolve o dinheiro à conta: %s", s)
	}
	// cancelar confirmação sem baixa específica estorna tudo
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/cancelar-confirmacao", map[string]any{})
	expect(t, r, 200)
	if r.M()["valor_pago"] != "0.00" || r.M()["saldo"] != "995.00" {
		t.Fatalf("estorno total: %v", r.M())
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/cancelar-confirmacao", map[string]any{}), 409) // nada a estornar
	if s := contaSaldo(t, c, b.conta); s != "0.00" {
		t.Fatalf("saldo final: %s", s)
	}

	// agora pode cancelar; o cancelado sai da lista e dos cartões
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/cancelar", nil), 200)
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, b.pagar(nil)), 409)
	pg := c.do("GET", "/v1/financeiro/contas-a-pagar", nil).M()
	if pg["total"].(float64) != 0 {
		t.Fatalf("cancelado na lista: %v", pg["total"])
	}
	pg = c.do("GET", "/v1/financeiro/contas-a-pagar?status=cancelado", nil).M()
	if pg["total"].(float64) != 1 {
		t.Fatalf("filtro cancelado: %v", pg["total"])
	}
	// histórico e anotações
	var ev []map[string]any
	c.do("GET", "/v1/financeiro/contas-a-pagar/"+id+"/eventos", nil).JSON(&ev)
	if len(ev) < 5 {
		t.Fatalf("eventos: %d", len(ev))
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/anotacoes", map[string]any{"texto": "Combinado com o fornecedor"}), 201)
	if len(lista(t, c, "/v1/financeiro/contas-a-pagar/"+id+"/anotacoes")) != 1 {
		t.Fatal("anotação")
	}
}

func TestLancamentoPagoNaCriacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Pago")
	b := montarFin(t, c)

	r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pago": true, "data_pagamento": "2026-11-20"}))
	expect(t, r, 201)
	l := r.M()
	if l["status"] != "confirmado" || l["valor_pago"] != "500.00" || l["data_baixa"] != "2026-11-20" {
		t.Fatalf("recebido na criação: %v", l)
	}
	if s := contaSaldo(t, c, b.conta); s != "500.00" {
		t.Fatalf("recebimento entra na conta: %s", s)
	}

	// confirmação automática da forma: nasce baixado, a menos que peça "não"
	fm := lista(t, c, "/v1/financeiro/formas-pagamento")
	var pix map[string]any
	for _, f := range fm {
		if f["tipo"] == "pix" {
			pix = f
		}
	}
	expect(t, c.do("PUT", "/v1/financeiro/formas-pagamento/"+pix["id"].(string), map[string]any{"nome": pix["nome"], "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"forma_pagamento_id": pix["id"]}))
	expect(t, r, 201)
	if r.M()["status"] != "confirmado" {
		t.Fatalf("confirmação automática: %v", r.M()["status"])
	}
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"forma_pagamento_id": pix["id"], "pago": false}))
	expect(t, r, 201)
	if r.M()["status"] == "confirmado" {
		t.Fatal("pago=false deixa em aberto")
	}
	// forma só de receber não serve para pagar
	r = c.do("POST", "/v1/financeiro/formas-pagamento", map[string]any{"nome": "Só receber", "tipo": "outro", "disponivel_em": "receber"})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"forma_pagamento_id": r.M()["id"]})), 422)
	// plano de recebimento não serve para pagar, e a conta bancária precisa estar na loja
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"plano_conta_id": b.receita})), 422)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"plano_conta_id": nil})), 422)
}

func TestLancamentoParcelado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Parcelas")
	b := montarFin(t, c)

	r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "100,00", "desconto": "1,00", "vencimento": "2026-12-01",
		"parcelamento": map[string]any{"quantidade": 3}}))
	expect(t, r, 201)
	l := r.M()
	grupo := l["parcelas_grupo"].([]any)
	if len(grupo) != 3 || l["parcela"].(float64) != 1 || l["parcelas"].(float64) != 3 {
		t.Fatalf("parcelas: %v", l)
	}
	// 100,00 em 3 = 33,33 + 33,33 + 33,34; o desconto de 1,00 também se reparte (0,33 / 0,33 / 0,34)
	esperado := []struct{ valor, venc string }{{"33.00", "2026-12-01"}, {"33.00", "2026-12-31"}, {"33.00", "2027-01-30"}}
	soma := 0.0
	for i, p := range grupo {
		m := p.(map[string]any)
		if m["vencimento"] != esperado[i].venc {
			t.Fatalf("parcela %d: vencimento %v", i+1, m["vencimento"])
		}
		var v float64
		fmt.Sscan(m["valor"].(string), &v)
		soma += v
		if m["parcela"].(float64) != float64(i+1) {
			t.Fatalf("ordem das parcelas: %v", grupo)
		}
	}
	if fmt.Sprintf("%.2f", soma) != "99.00" {
		t.Fatalf("as parcelas somam %.2f; devia ser o total 99,00", soma)
	}
	// números sequenciais, cada parcela é um lançamento
	pg := c.do("GET", "/v1/financeiro/contas-a-receber", nil).M()
	if pg["total"].(float64) != 3 || pg["soma"] != "99.00" {
		t.Fatalf("lista: %v %v", pg["total"], pg["soma"])
	}
	// parcelas digitadas, com a soma conferida
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "100,00", "parcelamento": map[string]any{"itens": []map[string]any{
		{"vencimento": "2026-12-01", "valor": "70,00"}, {"vencimento": "2026-12-15", "valor": "20,00"}}}}))
	expect(t, r, 422)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "100,00", "parcelamento": map[string]any{"itens": []map[string]any{
		{"vencimento": "2026-12-01", "valor": "70,00"}, {"vencimento": "2026-12-15", "valor": "30,00"}}}}))
	expect(t, r, 201)
	if r.M()["valor"] != "70.00" || len(r.M()["parcelas_grupo"].([]any)) != 2 {
		t.Fatalf("parcelas digitadas: %v", r.M())
	}
	// o máximo da forma de pagamento vale (padrão 12)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"parcelamento": map[string]any{"quantidade": 13}})), 422)
	// valor pequeno demais para tantas parcelas
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"valor": "0,05", "parcelamento": map[string]any{"quantidade": 10}})), 422)
	// pago não vale para parcelado
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pago": true, "parcelamento": map[string]any{"quantidade": 2}})), 422)
	// cada parcela tem a sua baixa; a primeira quita só ela
	first := grupo[0].(map[string]any)["id"].(string)
	r = c.do("POST", "/v1/financeiro/contas-a-receber/"+first+"/baixas", map[string]any{})
	expect(t, r, 200)
	g := r.M()["parcelas_grupo"].([]any)
	if g[0].(map[string]any)["status"] != "confirmado" || g[1].(map[string]any)["status"] == "confirmado" {
		t.Fatalf("baixa de uma parcela: %v", g)
	}
}

func TestLancamentoRateio(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Rateio")
	b := montarFin(t, c)

	rateio := func(a, b2 string) []map[string]any {
		return []map[string]any{{"plano_conta_id": b.despesa, "percentual": a}, {"plano_conta_id": b.despesa2, "percentual": b2, "centro_custo_id": b.centro}}
	}
	// a soma tem de ser 100%
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"plano_conta_id": nil, "rateio": rateio("60", "30")})), 422)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"plano_conta_id": nil, "rateio": rateio("60", "50")})), 422)
	// conta de recebimento não rateia um pagamento
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"plano_conta_id": nil, "rateio": []map[string]any{{"plano_conta_id": b.receita, "percentual": "100"}}})), 422)

	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "100,01", "plano_conta_id": nil, "rateio": rateio("33,33", "66,67")}))
	expect(t, r, 201)
	l := r.M()
	rt := l["rateio"].([]any)
	if len(rt) != 2 || l["plano_conta_id"] != b.despesa {
		t.Fatalf("rateio: %v", l)
	}
	// 100,01 * 33,33% = 33,33 e o resto (66,68) vai para a última linha
	if rt[0].(map[string]any)["valor"] != "33.33" || rt[1].(map[string]any)["valor"] != "66.68" || rt[1].(map[string]any)["centro_custo_nome"] != "Loja principal" {
		t.Fatalf("valores do rateio: %v", rt)
	}
	// o filtro por plano de contas enxerga também as linhas do rateio
	pg := c.do("GET", "/v1/financeiro/contas-a-pagar?plano_conta_id="+b.despesa2, nil).M()
	if pg["total"].(float64) != 1 {
		t.Fatalf("filtro por plano do rateio: %v", pg["total"])
	}
	pg = c.do("GET", "/v1/financeiro/contas-a-pagar?centro_custo_id="+b.centro, nil).M()
	if pg["total"].(float64) != 1 {
		t.Fatalf("filtro por centro do rateio: %v", pg["total"])
	}
	// o centro em uso não se exclui
	expect(t, c.do("DELETE", "/v1/centros-custo/"+b.centro, nil), 409)
	// editar para tirar o rateio
	r = c.do("PUT", "/v1/financeiro/contas-a-pagar/"+l["id"].(string), b.pagar(nil))
	expect(t, r, 200)
	if len(r.M()["rateio"].([]any)) != 0 {
		t.Fatalf("o rateio devia sair: %v", r.M()["rateio"])
	}
}

func TestListaECartoesFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Lista")
	b := montarFin(t, c)
	hoje := relogioFixo(t).Format("2006-01-02")

	mk := func(desc, venc, valor string) string {
		r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"descricao": desc, "vencimento": venc, "valor": valor}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	atrasado := mk("Atrasado", "2020-01-10", "100,00")
	mk("Hoje", hoje, "200,00")
	mk("Futuro", "2099-01-10", "300,00")
	pago := mk("Pago", "2099-02-10", "400,00")
	parcial := mk("Parcial", "2099-03-10", "50,00")
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+pago+"/baixas", map[string]any{}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+parcial+"/baixas", map[string]any{"valor": "20,00"}), 200)

	pg := c.do("GET", "/v1/financeiro/contas-a-receber", nil).M()
	rs := pg["resumo"].(map[string]any)
	card := func(k string) (float64, string) {
		m := rs[k].(map[string]any)
		return m["quantidade"].(float64), m["valor"].(string)
	}
	if q, v := card("total"); q != 5 || v != "1050.00" {
		t.Fatalf("total: %v %v", q, v)
	}
	if q, v := card("vencidos"); q != 1 || v != "100.00" {
		t.Fatalf("vencidos: %v %v", q, v)
	}
	if q, v := card("vencem_hoje"); q != 1 || v != "200.00" {
		t.Fatalf("vencem hoje: %v %v", q, v)
	}
	if q, v := card("a_vencer"); q != 2 || v != "330.00" { // futuro 300 + saldo da parcial 30
		t.Fatalf("a vencer: %v %v", q, v)
	}
	if q, v := card("pagos"); q != 1 || v != "420.00" { // quitado 400 + 20 baixados da parcial
		t.Fatalf("pagos: %v %v", q, v)
	}
	// os cartões ignoram o filtro de status, a lista não
	pg = c.do("GET", "/v1/financeiro/contas-a-receber?status=atrasado", nil).M()
	if pg["total"].(float64) != 1 || pg["items"].([]any)[0].(map[string]any)["id"] != atrasado || pg["resumo"].(map[string]any)["total"].(map[string]any)["quantidade"].(float64) != 5 {
		t.Fatalf("filtro atrasado: %v", pg)
	}
	for status, esperado := range map[string]float64{"confirmado": 1, "parcial": 1, "em_aberto": 2, "vencem_hoje": 1, "a_vencer": 2, "cancelado": 0} {
		pg = c.do("GET", "/v1/financeiro/contas-a-receber?status="+status, nil).M()
		if pg["total"].(float64) != esperado {
			t.Fatalf("status %s: %v (esperado %v)", status, pg["total"], esperado)
		}
	}
	// período, busca, valor e ordenação
	pg = c.do("GET", "/v1/financeiro/contas-a-receber?de=2099-01-01&ate=2099-02-28", nil).M()
	if pg["total"].(float64) != 2 {
		t.Fatalf("período: %v", pg["total"])
	}
	pg = c.do("GET", "/v1/financeiro/contas-a-receber?q=futuro", nil).M()
	if pg["total"].(float64) != 1 {
		t.Fatalf("busca: %v", pg["total"])
	}
	pg = c.do("GET", "/v1/financeiro/contas-a-receber?valor_de=250&valor_ate=350", nil).M()
	if pg["total"].(float64) != 1 {
		t.Fatalf("faixa de valor: %v", pg["total"])
	}
	pg = c.do("GET", "/v1/financeiro/contas-a-receber?sort=valor&order=desc&per_page=2", nil).M()
	it := pg["items"].([]any)
	if len(it) != 2 || it[0].(map[string]any)["descricao"] != "Pago" || pg["total"].(float64) != 5 {
		t.Fatalf("ordenação/paginação: %v", it)
	}
	if pg["ultimo_em"] == nil {
		t.Fatal("ultimo_em")
	}

	// baixa em lote: ignora quem já está quitado
	var ids []string
	for _, x := range c.do("GET", "/v1/financeiro/contas-a-receber", nil).M()["items"].([]any) {
		ids = append(ids, x.(map[string]any)["id"].(string))
	}
	r := c.do("POST", "/v1/financeiro/contas-a-receber/baixar-lote", map[string]any{"ids": ids, "data": "2026-11-08", "conta_bancaria_id": b.conta2})
	expect(t, r, 200)
	if r.M()["baixados"].(float64) != 4 || r.M()["ignorados"].(float64) != 1 {
		t.Fatalf("lote: %v", r.M())
	}
	pg = c.do("GET", "/v1/financeiro/contas-a-receber", nil).M()
	if q := pg["resumo"].(map[string]any)["pagos"].(map[string]any)["quantidade"].(float64); q != 5 {
		t.Fatalf("tudo quitado: %v", q)
	}
	// a baixa em lote usa a conta informada: 1000 + 100+200+300+30 (o pago e o parcial já estavam na conta 1)
	if s := contaSaldo(t, c, b.conta2); s != "1630.00" {
		t.Fatalf("saldo da conta do lote: %s", s)
	}
	// excluir: com baixa não pode; sem baixa sim
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/excluir", map[string]any{"ids": ids[:1]}), 409)
	novo := mk("Sem baixa", "2099-05-05", "10,00")
	r = c.do("POST", "/v1/financeiro/contas-a-receber/excluir", map[string]any{"ids": []string{novo}})
	expect(t, r, 200)
	if r.M()["afetados"].(float64) != 1 {
		t.Fatalf("excluir: %v", r.M())
	}
	expect(t, c.do("GET", "/v1/financeiro/contas-a-receber/"+novo, nil), 404)
	// duplicar
	r = c.do("POST", "/v1/financeiro/contas-a-receber/"+atrasado+"/duplicar", nil)
	expect(t, r, 201)
	if r.M()["status"] != "atrasado" || r.M()["valor_pago"] != "0.00" || r.M()["id"] == atrasado {
		t.Fatalf("duplicar: %v", r.M())
	}
}

func TestContasFixas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Fixas")
	b := montarFin(t, c)
	fixa := func(extra map[string]any) map[string]any {
		m := map[string]any{"descricao": "Aluguel da loja", "valor": "2.500,00", "plano_conta_id": b.despesa, "forma_pagamento_id": b.boleto, "conta_bancaria_id": b.conta,
			"proximo_vencimento": "2099-12-05"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	// gera a primeira fatura ao salvar
	r := c.do("POST", "/v1/financeiro/contas-fixas", fixa(map[string]any{"repeticao": "vezes", "repeticao_vezes": 2}))
	expect(t, r, 201)
	cf := r.M()
	id := cf["id"].(string)
	if cf["gerados"].(float64) != 1 || cf["proximo_vencimento"] != "2100-01-05" || cf["situacao"] != "ativa" || cf["gerar_dias_antes"].(float64) != 5 || cf["unidade"] != "mes" {
		t.Fatalf("conta fixa: %v", cf)
	}
	pg := c.do("GET", "/v1/financeiro/contas-a-pagar?de=2099-12-01&ate=2099-12-31", nil).M()
	if pg["total"].(float64) != 1 {
		t.Fatalf("fatura gerada: %v", pg["total"])
	}
	fatura := pg["items"].([]any)[0].(map[string]any)
	if fatura["origem"] != "conta_fixa" || fatura["vencimento"] != "2099-12-05" || fatura["valor"] != "2500.00" {
		t.Fatalf("fatura: %v", fatura)
	}
	// a próxima (2100-01-05) ainda está longe: só gera quando chega a hora
	r = c.do("POST", "/v1/financeiro/contas-fixas/gerar", nil)
	expect(t, r, 200)
	if r.M()["gerados"].(float64) != 0 {
		t.Fatalf("gerar antes da hora: %v", r.M())
	}
	// gerar já a segunda: a conta encerra (2 vezes)
	r = c.do("POST", "/v1/financeiro/contas-fixas/"+id+"/gerar-agora", nil)
	expect(t, r, 200)
	if r.M()["gerados"].(float64) != 2 || r.M()["situacao"] != "encerrada" {
		t.Fatalf("encerrar: %v", r.M())
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas/"+id+"/gerar-agora", nil), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas/"+id+"/pausar", nil), 409)

	// o vencimento de 31 não desliza (31/01 + 1 mês = 28/02) e a que vence logo gera pelo "gerar"
	r = c.do("POST", "/v1/financeiro/contas-fixas", fixa(map[string]any{"descricao": "Assinatura", "proximo_vencimento": "2099-01-31", "gerar_agora": false}))
	expect(t, r, 201)
	assin := r.M()
	if assin["gerados"].(float64) != 0 {
		t.Fatalf("não devia gerar: %v", assin)
	}
	r = c.do("POST", "/v1/financeiro/contas-fixas/"+assin["id"].(string)+"/gerar-agora", nil)
	expect(t, r, 200)
	if r.M()["proximo_vencimento"] != "2099-02-28" {
		t.Fatalf("próximo vencimento: %v", r.M()["proximo_vencimento"])
	}
	r = c.do("POST", "/v1/financeiro/contas-fixas/"+assin["id"].(string)+"/gerar-agora", nil)
	if r.M()["proximo_vencimento"] != "2099-03-31" {
		t.Fatalf("a série volta ao dia 31: %v", r.M()["proximo_vencimento"])
	}
	// conta com data de geração vencida: o "gerar" cria as faturas pendentes
	antigo := relogioFixo(t).AddDate(0, 0, -40).Format("2006-01-02")
	r = c.do("POST", "/v1/financeiro/contas-fixas", fixa(map[string]any{"descricao": "Internet", "proximo_vencimento": antigo, "gerar_agora": false}))
	expect(t, r, 201)
	r = c.do("POST", "/v1/financeiro/contas-fixas/gerar", nil)
	expect(t, r, 200)
	if r.M()["gerados"].(float64) != 2 { // a de 40 dias atrás e a seguinte (há ~10 dias)
		t.Fatalf("gerar pendentes: %v", r.M())
	}
	// pausar e reativar
	r = c.do("POST", "/v1/financeiro/contas-fixas/"+assin["id"].(string)+"/pausar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "pausada" {
		t.Fatal("pausar")
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas/"+assin["id"].(string)+"/gerar-agora", nil), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas/"+assin["id"].(string)+"/reativar", nil), 200)
	// lista e filtros
	l := c.do("GET", "/v1/financeiro/contas-fixas?situacao=encerrada", nil).M()
	if l["total"].(float64) != 1 {
		t.Fatalf("lista: %v", l["total"])
	}
	// editar mantém a série; excluir não apaga as faturas
	r = c.do("PUT", "/v1/financeiro/contas-fixas/"+assin["id"].(string), fixa(map[string]any{"descricao": "Assinatura anual", "valor": "99,90", "proximo_vencimento": "2099-03-31"}))
	expect(t, r, 200)
	if r.M()["descricao"] != "Assinatura anual" || r.M()["valor"] != "99.90" || r.M()["gerados"].(float64) != 2 {
		t.Fatalf("editar: %v", r.M())
	}
	expect(t, c.do("DELETE", "/v1/financeiro/contas-fixas/"+assin["id"].(string), nil), 204)
	expect(t, c.do("GET", "/v1/financeiro/contas-fixas/"+assin["id"].(string), nil), 404)
	pg = c.do("GET", "/v1/financeiro/contas-a-pagar?q=Assinatura", nil).M()
	if pg["total"].(float64) != 2 {
		t.Fatalf("as faturas ficam: %v", pg["total"])
	}
}

func TestTransferenciaEntreContas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Transf")
	b := montarFin(t, c)

	body := map[string]any{"conta_origem_id": b.conta2, "conta_destino_id": b.conta, "valor": "250,00", "forma_pagamento_id": b.din, "vencimento": "2026-11-08"}
	expect(t, c.do("POST", "/v1/financeiro/transferencias", map[string]any{"conta_origem_id": b.conta, "conta_destino_id": b.conta, "valor": "10", "forma_pagamento_id": b.din}), 422)
	r := c.do("POST", "/v1/financeiro/transferencias", body)
	expect(t, r, 201)
	tr := r.M()
	saida, entrada := tr["saida"].(map[string]any), tr["entrada"].(map[string]any)
	if tr["descricao"] != "Transferência entre contas" || tr["valor"] != "250.00" || saida["tipo"] != "pagar" || entrada["tipo"] != "receber" ||
		saida["status"] != "confirmado" || entrada["status"] != "confirmado" || saida["plano_conta_codigo"] != "1.5.2" || entrada["plano_conta_codigo"] != "2.3.1" {
		t.Fatalf("transferência: %v", tr)
	}
	if contaSaldo(t, c, b.conta2) != "750.00" || contaSaldo(t, c, b.conta) != "250.00" {
		t.Fatalf("saldos: %s / %s", contaSaldo(t, c, b.conta2), contaSaldo(t, c, b.conta))
	}
	// os dois lançamentos nascem quitados e pertencem à transferência
	id := saida["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/cancelar-confirmacao", map[string]any{}), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+id+"/baixas", map[string]any{}), 409)
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+id, b.pagar(nil)), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/excluir", map[string]any{"ids": []string{id}}), 409)
	l := c.do("GET", "/v1/financeiro/transferencias", nil).M()
	if l["total"].(float64) != 1 {
		t.Fatalf("lista de transferências: %v", l)
	}
	expect(t, c.do("DELETE", "/v1/financeiro/transferencias/"+tr["id"].(string), nil), 204)
	if contaSaldo(t, c, b.conta2) != "1000.00" || contaSaldo(t, c, b.conta) != "0.00" {
		t.Fatalf("saldos depois de desfazer: %s / %s", contaSaldo(t, c, b.conta2), contaSaldo(t, c, b.conta))
	}
	if c.do("GET", "/v1/financeiro/transferencias", nil).M()["total"].(float64) != 0 {
		t.Fatal("a transferência desfeita sai da lista")
	}
	expect(t, c.do("GET", "/v1/financeiro/contas-a-pagar/"+id, nil), 404)

	// a pessoa de cada lado vai para o lançamento dele; pessoa de outra empresa é recusada
	forn := fornecedor(t, c, "42407426000104", "Fornecedor Transf")
	cli := c.do("POST", "/v1/clientes", clientePF("52998224725", "Cliente Transf", "Salvador"))
	expect(t, cli, 201)
	body["pessoa_origem_id"], body["pessoa_destino_id"] = forn, cli.M()["id"]
	r = c.do("POST", "/v1/financeiro/transferencias", body)
	expect(t, r, 201)
	tr = r.M()
	pessoaDe := func(lado, rota string) any {
		return c.do("GET", "/v1/financeiro/"+rota+"/"+tr[lado].(map[string]any)["id"].(string), nil).M()["pessoa_id"]
	}
	if a, b := pessoaDe("saida", "contas-a-pagar"), pessoaDe("entrada", "contas-a-receber"); a != forn || b != cli.M()["id"] {
		t.Fatalf("pessoas da transferência: %v / %v", a, b)
	}
	outra, _ := h.empresa("Fin Transf B")
	body["pessoa_origem_id"] = fornecedor(t, outra, "42407426000104", "Fornecedor de fora")
	delete(body, "pessoa_destino_id")
	expect(t, c.do("POST", "/v1/financeiro/transferencias", body), 422)
}

func TestFinanceiroPermissoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin Perm")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	// funcionária de um grupo que só vê contas a receber
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	r = c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Cobrança", "permissoes": []string{"financeiro.receber.ver", "financeiro.receber.criar", "financeiro.auxiliares.ver"}})
	expect(t, r, 201)
	grupo := r.M()["id"].(string)
	r = c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Cobradora", "email": "cobranca@fin.nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "cobranca-123"}})
	expect(t, r, 201)
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "cobranca@fin.nitrous.test", "senha": "cobranca-123"})
	expect(t, r, 200)
	u := &client{h: h, token: r.M()["access_token"].(string)}
	expect(t, u.do("GET", "/v1/financeiro/contas-a-pagar", nil), 403)
	expect(t, u.do("GET", "/v1/financeiro/contas-a-pagar/"+id, nil), 403)
	expect(t, u.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil)), 403)
	expect(t, u.do("GET", "/v1/financeiro/contas-a-receber", nil), 200)
	expect(t, u.do("POST", "/v1/financeiro/contas-a-receber", b.receber(nil)), 201)
	// pode ver o plano de contas, mas não editar nem baixar
	expect(t, u.do("GET", "/v1/financeiro/plano-contas", nil), 200)
	expect(t, u.do("POST", "/v1/financeiro/plano-contas", map[string]any{"nome": "x"}), 403)
	r = u.do("GET", "/v1/financeiro/contas-a-receber", nil)
	rid := r.M()["items"].([]any)[0].(map[string]any)["id"].(string)
	expect(t, u.do("POST", "/v1/financeiro/contas-a-receber/"+rid+"/baixas", map[string]any{}), 403)
	expect(t, u.do("POST", "/v1/financeiro/transferencias", map[string]any{"conta_origem_id": b.conta, "conta_destino_id": b.conta2, "valor": "1", "forma_pagamento_id": b.din}), 403)
}

func TestIsolamentoFinanceiro(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Fin A")
	bc, _ := h.empresa("Fin B")
	fa := montarFin(t, a)
	fb := montarFin(t, bc)

	r := a.do("POST", "/v1/financeiro/contas-a-pagar", fa.pagar(nil))
	expect(t, r, 201)
	idA := r.M()["id"].(string)
	// B não vê o lançamento da A e não consegue usar ids dela
	if bc.do("GET", "/v1/financeiro/contas-a-pagar", nil).M()["total"].(float64) != 0 {
		t.Fatal("B viu lançamentos da A")
	}
	expect(t, bc.do("GET", "/v1/financeiro/contas-a-pagar/"+idA, nil), 404)
	expect(t, bc.do("POST", "/v1/financeiro/contas-a-pagar/"+idA+"/baixas", map[string]any{}), 404)
	expect(t, bc.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(map[string]any{"plano_conta_id": fa.despesa})), 422)
	expect(t, bc.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(map[string]any{"conta_bancaria_id": fa.conta})), 422)
	expect(t, bc.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(map[string]any{"forma_pagamento_id": fa.boleto})), 422)
	expect(t, bc.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(map[string]any{"centro_custo_id": fa.centro})), 422)
	expect(t, bc.do("POST", "/v1/financeiro/contas-fixas", map[string]any{"descricao": "x", "valor": "1", "plano_conta_id": fa.despesa, "forma_pagamento_id": fb.boleto,
		"conta_bancaria_id": fb.conta, "proximo_vencimento": "2026-12-01"}), 422)
	expect(t, bc.do("POST", "/v1/financeiro/tabelas-rateio", map[string]any{"nome": "x", "disponivel_em": "pagar", "itens": []map[string]any{{"plano_conta_id": fa.despesa, "percentual": "100"}}}), 422)
	expect(t, bc.do("POST", "/v1/financeiro/categorias-dre", map[string]any{"nome": "x", "tipo": "despesa", "conta_ids": []string{fa.despesa}}), 422)
	expect(t, bc.do("GET", "/v1/financeiro/contas-bancarias/"+fa.conta, nil), 404)
	expect(t, bc.do("PUT", "/v1/financeiro/formas-pagamento/"+fa.boleto, map[string]any{"nome": "x", "tipo": "boleto"}), 404)
	expect(t, bc.do("DELETE", "/v1/financeiro/plano-contas/"+fa.despesa, nil), 404)

	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Fin B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	// FK composta: nem direto no banco uma linha da B aponta para dados da A
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO lancamentos (id, tenant_id, loja_id, numero, tipo, descricao, competencia, vencimento, valor, plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id)
		SELECT gen_random_uuid(), $1, $2, 99, 'pagar', 'x', now(), now(), 1, $3, f.id, c.id, s.id
		FROM formas_pagamento f, contas_bancarias c, situacoes_financeiro s WHERE f.tenant_id = $1 AND c.tenant_id = $1 AND s.tenant_id = $1 LIMIT 1`, tenantB, lojaB, fa.despesa)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"categorias_dre", "plano_contas", "contas_bancarias", "conta_bancaria_lojas", "situacoes_financeiro", "tabelas_rateio", "tabela_rateio_itens",
		"financeiro_config", "contas_fixas", "conta_fixa_rateios", "lancamentos", "lancamento_baixas", "lancamento_rateios", "extratos", "extrato_linhas"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fin MCP")
	b := montarFin(t, c)
	cli := clientePJ("11222333000181", "Cliente Fiado")
	r := c.do("POST", "/v1/clientes", cli)
	expect(t, r, 201)
	cliente := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": cliente, "vencimento": "2020-01-10"})), 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": cliente, "vencimento": "2099-01-10", "pago": true})), 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"vencimento": "2099-01-10"})), 201)

	s := h.sessaoMCP(t, c)
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_contas_a_receber", Arguments: map[string]any{"status": "atrasado"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":1`) || !strings.Contains(textoMCP(res), "Cliente Fiado") {
		t.Fatalf("listar_contas_a_receber: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_contas_a_pagar", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":1`) {
		t.Fatalf("listar_contas_a_pagar: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "resumo_financeiro", Arguments: map[string]any{"de": "2099-01-01", "ate": "2099-01-31"}})
	// recebido 500 (pago) e a pagar 1000
	if res.IsError || !strings.Contains(textoMCP(res), `"quitado":"500.00"`) || !strings.Contains(textoMCP(res), `"resultado_previsto":"-500.00"`) || !strings.Contains(textoMCP(res), "Banco Teste PJ") {
		t.Fatalf("resumo_financeiro: %s", textoMCP(res))
	}
	// a chave só de leitura não grava; a escrita do financeiro é criar_lancamento e baixar_lancamento, com aprovação (P-01b)
	if _, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_conta_a_pagar", Arguments: map[string]any{}}); err == nil {
		t.Fatal("criar_conta_a_pagar não existe: a ferramenta é criar_lancamento")
	}
}
