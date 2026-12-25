package pagseguro

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/adquirentes/adquirentestest"
)

const (
	t1 = "AA000000000000000000000000000001" // Visa à vista, 100,00
	t2 = "AA000000000000000000000000000002" // Mastercard 3x de 100,00 (recebimento múltiplo)
	t3 = "AA000000000000000000000000000003" // Visa débito, 50,00
	t4 = "AA000000000000000000000000000004" // Elo 3x, recebimento único, 150,00
	t5 = "AA000000000000000000000000000005" // Elo à vista, 200,00 (antecipada)
)

func TestContratoComum(t *testing.T) {
	for _, f := range []string{"transacional.json", "financeiro.json", "cashouts.json", "antecipacao.json", "ajustes.json", "saque.json"} {
		t.Run(f, func(t *testing.T) { adquirentestest.Contrato(t, Adaptador{}, "pagseguro", adquirentestest.Ler(t, f)) })
	}
}

func TestTransacional(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "transacional.json")
	if a.Codigo != "126984538" || a.Layout != "EDI-transactional" || adquirentestest.Dia(a.DataReferencia) != "2026-11-16" || len(a.Transacoes) != 5 || len(a.Pagamentos) != 0 {
		t.Fatalf("cabeçalho: %s %s %s %d", a.Codigo, a.Layout, adquirentestest.Dia(a.DataReferencia), len(a.Transacoes))
	}
	// Pix e a parte secundária do split não entram
	if adquirentestest.Por(a, "BB000000000000000000000000000001").Chave != "" || adquirentestest.Por(a, "BB000000000000000000000000000002").Chave != "" {
		t.Fatal("Pix e split secundário não são cartão")
	}
	v := adquirentestest.Por(a, t1)
	if !v.Capturada || v.Metodo != "credito" || v.Bandeira != "Visa" || v.Autorizacao != "A10001" || v.RefExterna != "PED-1001" || v.Cartao != "3917" || v.NumParcelas != 1 || !v.Bruto.Equal(decimal.RequireFromString("100")) {
		t.Fatalf("à vista: %+v", v)
	}
	if v.CapturadaEm.Format("2006-01-02 15:04") != "2026-11-16 10:15" {
		t.Fatalf("captura: %v", v.CapturadaEm)
	}
	if p := v.Parcelas[0]; len(v.Parcelas) != 1 || p.Numero != 1 || !p.Bruto.Equal(decimal.RequireFromString("100")) || !p.Liquido.Equal(decimal.RequireFromString("97.5")) || !p.TaxaMDR.Equal(decimal.RequireFromString("2.5")) || adquirentestest.Dia(p.Previsao) != "2026-12-16" || !p.PagoEm.IsZero() {
		t.Fatalf("parcela à vista: %+v", v.Parcelas)
	}
	pc := adquirentestest.Por(a, t2) // uma linha por parcela
	if pc.NumParcelas != 3 || len(pc.Parcelas) != 3 || !pc.Bruto.Equal(decimal.RequireFromString("300")) || pc.Bandeira != "Mastercard" {
		t.Fatalf("parcelado: %+v", pc)
	}
	datas := []string{"2026-12-16", "2027-01-15", "2027-02-14"}
	for i, p := range pc.Parcelas {
		if p.Numero != i+1 || !p.Bruto.Equal(decimal.RequireFromString("100")) || !p.Liquido.Equal(decimal.RequireFromString("96.5")) || !p.TaxaMDR.Equal(decimal.RequireFromString("3.5")) || adquirentestest.Dia(p.Previsao) != datas[i] {
			t.Fatalf("parcela %d: %+v", i+1, p)
		}
	}
	db := adquirentestest.Por(a, t3) // débito: quantidade 00 vira 1 parcela
	if db.Metodo != "debito" || db.NumParcelas != 1 || len(db.Parcelas) != 1 || !db.Parcelas[0].Liquido.Equal(decimal.RequireFromString("49.5")) {
		t.Fatalf("débito: %+v", db)
	}
	u := adquirentestest.Por(a, t4) // recebimento único de 3x: três parcelas iguais na mesma data
	if u.NumParcelas != 3 || len(u.Parcelas) != 3 {
		t.Fatalf("único: %+v", u)
	}
	soma, somaL := decimal.Zero, decimal.Zero
	for i, p := range u.Parcelas {
		if p.Numero != i+1 || adquirentestest.Dia(p.Previsao) != "2026-12-16" || !p.Bruto.Equal(decimal.RequireFromString("50")) || !p.Liquido.Equal(decimal.RequireFromString("48.5")) {
			t.Fatalf("parcela única %d: %+v", i+1, p)
		}
		soma, somaL = soma.Add(p.Bruto), somaL.Add(p.Liquido)
	}
	if !soma.Equal(decimal.RequireFromString("150")) || !somaL.Equal(decimal.RequireFromString("145.5")) {
		t.Fatalf("somas: %s %s", soma, somaL)
	}
}

func TestFinanceiroEPagamento(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "financeiro.json") // o registro de saldo não vira venda
	if a.Layout != "EDI-financial" || adquirentestest.Dia(a.DataReferencia) != "2026-12-16" || len(a.Transacoes) != 3 || len(a.Pagamentos) != 0 {
		t.Fatalf("financeiro: %s %s %d %d", a.Layout, adquirentestest.Dia(a.DataReferencia), len(a.Transacoes), len(a.Pagamentos))
	}
	p := adquirentestest.Por(a, t1).Parcelas[0]
	if adquirentestest.Dia(p.PagoEm) != "2026-12-16" || p.PagamentoChave != "CO-20261216" || !p.Liquido.Equal(decimal.RequireFromString("97.5")) || p.Antecipada {
		t.Fatalf("parcela paga: %+v", p)
	}
	if pc := adquirentestest.Por(a, t2).Parcelas; len(pc) != 1 || pc[0].Numero != 1 || adquirentestest.Dia(pc[0].PagoEm) != "2026-12-16" || adquirentestest.Dia(pc[0].Previsao) != "2026-12-16" {
		t.Fatalf("1ª parcela do parcelado: %+v", pc)
	}
	if pc := adquirentestest.Por(a, t4).Parcelas; len(pc) != 3 || adquirentestest.Dia(pc[2].PagoEm) != "2026-12-16" {
		t.Fatalf("único pago: %+v", pc)
	}
	c := adquirentestest.LerArquivo(t, Adaptador{}, "cashouts.json") // um depósito por código de cashout, somando os arranjos
	if c.Layout != "EDI-cashouts" || len(c.Transacoes) != 0 || len(c.Pagamentos) != 1 {
		t.Fatalf("cashout: %+v", c)
	}
	if g := c.Pagamentos[0]; g.Chave != "CO-20261216" || !g.Valor.Equal(decimal.RequireFromString("339.5")) || adquirentestest.Dia(g.Data) != "2026-12-16" || g.Banco != "341" || g.Agencia != "1234" || g.Conta != "56789-0" || g.Carteira != "Vários arranjos" {
		t.Fatalf("depósito: %+v", g)
	}
}

func TestAntecipacao(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "antecipacao.json")
	if a.Layout != "EDI-cashouts+financial" {
		t.Fatalf("layout: %s", a.Layout)
	}
	p := adquirentestest.Por(a, t5).Parcelas[0]
	if !p.Antecipada || !p.TaxaAntecipacao.Equal(decimal.RequireFromString("3.9")) || !p.Liquido.Equal(decimal.RequireFromString("191.1")) || !p.TaxaMDR.Equal(decimal.RequireFromString("5")) || adquirentestest.Dia(p.PagoEm) != "2026-11-17" || adquirentestest.Dia(p.OriginalEm) != "2026-12-20" {
		t.Fatalf("antecipada: %+v", p)
	}
	if !p.Bruto.Equal(p.Liquido.Add(p.Taxa())) {
		t.Fatalf("bruto = líquido + taxas: %+v", p)
	}
	if len(a.Pagamentos) != 1 || !a.Pagamentos[0].Valor.Equal(decimal.RequireFromString("191.1")) || a.Pagamentos[0].Chave != p.PagamentoChave {
		t.Fatalf("depósito da antecipação: %+v", a.Pagamentos)
	}
}

func TestAjustes(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "ajustes.json")
	if len(a.Transacoes) != 3 {
		t.Fatalf("transações: %d", len(a.Transacoes))
	}
	deb := adquirentestest.Por(a, t3) // cancelamento e a taxa descontada por ele, juntos
	if deb.Capturada || len(deb.Eventos) != 2 {
		t.Fatalf("débito: %+v", deb)
	}
	var cancel, taxa adquirentes.Evento
	for _, e := range deb.Eventos {
		if e.Valor.IsPositive() {
			cancel = e
		} else {
			taxa = e
		}
	}
	if cancel.Tipo != adquirentes.EvCancelamento || !cancel.Valor.Equal(decimal.RequireFromString("50")) || adquirentestest.Dia(cancel.Data) != "2026-12-17" || !taxa.Cobrado.Equal(decimal.RequireFromString("1")) || taxa.Chave == cancel.Chave {
		t.Fatalf("eventos: %+v %+v", cancel, taxa)
	}
	if e := adquirentestest.Por(a, t2).Eventos; len(e) != 1 || e[0].Tipo != adquirentes.EvCancelamento || !e[0].Valor.Equal(decimal.RequireFromString("100")) {
		t.Fatalf("cancelamento parcial: %+v", e)
	}
	if e := adquirentestest.Por(a, t1).Eventos; len(e) != 1 || e[0].Tipo != adquirentes.EvChargeback || !e[0].Valor.Equal(decimal.RequireFromString("100")) {
		t.Fatalf("chargeback: %+v", e)
	}
	// a chave do evento não depende do código do lançamento da API: o mesmo fato em dois extratos vale uma vez
	b := strings.ReplaceAll(string(adquirentestest.Ler(t, "ajustes.json")), "ADJ-", "OUTRO-")
	x, err := Adaptador{}.Ler("x.json", []byte(b))
	if err != nil || adquirentestest.Por(x, t1).Eventos[0].Chave != adquirentestest.Por(a, t1).Eventos[0].Chave {
		t.Fatalf("chave do evento: %v", err)
	}
}

func TestSaque(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "saque.json") // saque do saldo é depósito no banco; cashout para o saldo da carteira não é
	if len(a.Pagamentos) != 1 || a.Pagamentos[0].Chave != "FIN-SAQUE-1" || !a.Pagamentos[0].Valor.Equal(decimal.RequireFromString("245")) || adquirentestest.Dia(a.Pagamentos[0].Data) != "2026-12-18" || a.Pagamentos[0].Banco != "341" {
		t.Fatalf("saque: %+v", a.Pagamentos)
	}
}

func TestFormasDeEntrega(t *testing.T) {
	base := string(adquirentestest.Ler(t, "transacional.json"))
	// só a lista de registros, e uma lista de páginas
	var lista strings.Builder
	lista.WriteString("[")
	lista.WriteString(base)
	lista.WriteString(",")
	lista.WriteString(string(adquirentestest.Ler(t, "financeiro.json")))
	lista.WriteString("]")
	a, err := Adaptador{}.Ler("paginas.json", []byte(lista.String()))
	if err != nil || len(a.Transacoes) != 5 || a.Layout != "EDI-financial+transactional" {
		t.Fatalf("lista de páginas: %v %+v", err, a)
	}
	// mesma chave de lançamento com conteúdo diferente: recusa
	m := strings.Replace(base, `"codigo_venda": "PED-1001"`, `"codigo_venda": "PED-9999"`, 1)
	dois := `[` + base + `,` + m + `]`
	if _, err := (Adaptador{}).Ler("x.json", []byte(dois)); err == nil || !strings.Contains(err.Error(), "duas vezes") {
		t.Fatalf("lançamento repetido com valores diferentes: %v", err)
	}
	if x, err := (Adaptador{}).Ler("x.json", []byte(`[`+base+`,`+base+`]`)); err != nil || len(x.Transacoes) != 5 {
		t.Fatalf("página repetida: %v", err)
	}
}

func TestRecusas(t *testing.T) {
	casos := map[string]string{
		"json de outra coisa":  `{"Conciliation": {"Header": 1}}`,
		"sem movimentos":       `{"detalhes": []}`,
		"registro cortado":     `{"detalhes": [{"tipo_registro":"1","tipo_evento":"1","tipo_transacao":"1","meio_pagamento":"3","codigo_transacao":"X","data_venda_ajuste":"2026-11-16"}]}`,
		"detalhes não é lista": `{"detalhes": {"a":1}}`,
		"lista de números":     `[1,2,3]`,
		"cashout sem código":   `{"detalhes":[{"tipo_registro":"4","data_cashout":"2026-12-16","valor_cashout":1,"tipo_cashout":"Banco"}]}`,
	}
	for nome, c := range casos {
		if _, err := (Adaptador{}).Ler("x.json", []byte(c)); err == nil {
			t.Errorf("%s: deveria recusar", nome)
		}
	}
	if _, err := (Adaptador{}).Ler("x.json", []byte(`<?xml version="1.0"?><Conciliation/>`)); err == nil || !strings.Contains(err.Error(), "PagBank") {
		t.Fatalf("mensagem: %v", err)
	}
}

// Dois cancelamentos parciais do mesmo valor no mesmo dia da mesma venda são dois fatos; o mesmo fato nos dois extratos é um só.
func TestEventosIguaisNoMesmoDia(t *testing.T) {
	evento := func(cod, hora, ur string) string {
		return `{"movimento_api_codigo":"` + cod + `","tipo_registro":"1","estabelecimento":"1","tipo_evento":"6","tipo_transacao":"1","meio_pagamento":"3","codigo_transacao":"X1",` +
			`"data_venda_ajuste":"2026-12-17","hora_venda_ajuste":"` + hora + `","codigo_ur":"` + ur + `","valor_total_transacao":30}`
	}
	a, err := Adaptador{}.Ler("x.json", []byte(`{"detalhes":[`+evento("M1", "09:00:00", "UR-A")+`,`+evento("M2", "15:30:00", "UR-A")+`]}`))
	if err != nil || len(a.Transacoes) != 1 || len(a.Transacoes[0].Eventos) != 2 || a.Transacoes[0].Eventos[0].Chave == a.Transacoes[0].Eventos[1].Chave {
		t.Fatalf("dois cancelamentos iguais: %v %+v", err, a)
	}
	x, _ := Adaptador{}.Ler("x.json", []byte(`{"detalhes":[`+evento("M1", "09:00:00", "UR-A")+`]}`))
	y, _ := Adaptador{}.Ler("y.json", []byte(`{"detalhes":[`+evento("OUTRO", "09:00:00", "UR-A")+`]}`))
	if x.Transacoes[0].Eventos[0].Chave != y.Transacoes[0].Eventos[0].Chave {
		t.Fatal("o mesmo evento em dois extratos deve ter a mesma chave")
	}
}
