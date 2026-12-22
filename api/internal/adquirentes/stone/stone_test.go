package stone

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes/adquirentestest"
)

func TestLerCaptura(t *testing.T) {
	a, err := Adaptador{}.Ler("captura.xml", adquirentestest.Ler(t, "captura.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if a.Codigo != "pp-0001" || a.DataReferencia.Format("2006-01-02") != "2026-11-16" || a.Layout != "2.5" {
		t.Fatalf("cabeçalho: %+v", a)
	}
	if len(a.Transacoes) != 4 || len(a.Pagamentos) != 0 {
		t.Fatalf("transações: %d", len(a.Transacoes))
	}
	t1 := a.Transacoes[0]
	if t1.Chave != "NSU-0001" || t1.RefExterna != "PED-1001" || !t1.Capturada || t1.Metodo != "credito" || t1.Bandeira != "Visa" || t1.Autorizacao != "A1B2C3" || t1.NumParcelas != 3 || !t1.Bruto.Equal(decimal.RequireFromString("300")) || t1.Terminal != "SN0001234567" {
		t.Fatalf("transação 1: %+v", t1)
	}
	if t1.CapturadaEm.Format("2006-01-02 15:04") != "2026-11-16 10:15" {
		t.Fatalf("captura: %v", t1.CapturadaEm)
	}
	if len(t1.Parcelas) != 3 {
		t.Fatalf("parcelas: %d", len(t1.Parcelas))
	}
	p := t1.Parcelas[1]
	if p.Numero != 2 || !p.Bruto.Equal(decimal.RequireFromString("100")) || !p.Liquido.Equal(decimal.RequireFromString("96.75")) || !p.TaxaMDR.Equal(decimal.RequireFromString("3.25")) || p.Previsao.Format("2006-01-02") != "2027-01-15" || !p.PagoEm.IsZero() || p.TaxaUnica {
		t.Fatalf("parcela 2: %+v", p)
	}
	if a.Transacoes[1].Metodo != "debito" || a.Transacoes[1].Bandeira != "Mastercard" {
		t.Fatalf("débito: %+v", a.Transacoes[1])
	}
	// cancelamento
	t3 := a.Transacoes[2]
	if t3.Bandeira != "Elo" || len(t3.Eventos) != 1 {
		t.Fatalf("cancelamento: %+v", t3)
	}
	ev := t3.Eventos[0]
	if ev.Tipo != "cancelamento" || ev.Chave != "0a1b2c3d-0004-4000-8000-000000000004" || !ev.Valor.Equal(decimal.RequireFromString("200")) || !ev.Cobrado.Equal(decimal.RequireFromString("193")) || ev.Cobranca.Format("2006-01-02") != "2026-11-17" || ev.Data.Format("2006-01-02") != "2026-11-16" {
		t.Fatalf("evento: %+v", ev)
	}
	// chargeback
	cb := a.Transacoes[3].Eventos[0]
	if cb.Tipo != "chargeback" || cb.Chave != "cb-1-1" || !cb.Valor.Equal(decimal.RequireFromString("98")) || cb.Cobranca.Format("2006-01-02") != "2026-12-02" || cb.Motivo != "4850" {
		t.Fatalf("chargeback: %+v", cb)
	}
}

func TestLerLiquidacao(t *testing.T) {
	a, err := Adaptador{}.Ler("liquidacao.xml", adquirentestest.Ler(t, "liquidacao.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Transacoes) != 2 || len(a.Pagamentos) != 1 {
		t.Fatalf("contagens: %d %d", len(a.Transacoes), len(a.Pagamentos))
	}
	t1 := a.Transacoes[0]
	if t1.Capturada || t1.Chave != "NSU-0001" || len(t1.Parcelas) != 1 {
		t.Fatalf("liquidação sem captura: %+v", t1)
	}
	p := t1.Parcelas[0]
	if p.PagoEm.Format("2006-01-02") != "2026-12-16" || p.PagamentoChave != "ad1d2d71-4a7e-4a20-8148-970ac66950d9" || p.Antecipada {
		t.Fatalf("parcela paga: %+v", p)
	}
	// taxa única + antecipação
	q := a.Transacoes[1].Parcelas[0]
	if !q.TaxaUnica || !q.TaxaMDR.Equal(decimal.RequireFromString("2.75")) || !q.Antecipada || q.OriginalEm.Format("2006-01-02") != "2026-11-17" {
		t.Fatalf("antecipada: %+v", q)
	}
	pg := a.Pagamentos[0]
	if pg.Chave != "900123" || !pg.Valor.Equal(decimal.RequireFromString("144")) || pg.Carteira != "Visa Crédito" || pg.Data.Format("2006-01-02") != "2026-12-16" || pg.Conta != "123456" {
		t.Fatalf("pagamento: %+v", pg)
	}
}

func TestLerGzipEErros(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(adquirentestest.Ler(t, "captura.xml"))
	zw.Close()
	a, err := Adaptador{}.Ler("x.xml.gz", buf.Bytes())
	if err != nil || len(a.Transacoes) != 4 {
		t.Fatalf("gzip: %v", err)
	}
	for nome, b := range map[string]string{"vazio": "", "texto": "isto não é xml", "outro xml": "<Outro><a/></Outro>", "json": `{"a":1}`, "sem cabeçalho": "<Conciliation><FinancialTransactions/></Conciliation>"} {
		if _, err := (Adaptador{}).Ler("x", []byte(b)); err == nil {
			t.Fatalf("%s: esperava erro", nome)
		} else if strings.Contains(err.Error(), "panic") {
			t.Fatal(err)
		}
	}
	if _, err := (Adaptador{}).Ler("x.gz", []byte{0x1f, 0x8b, 0x00, 0x01}); err == nil {
		t.Fatal("gzip inválido deveria falhar")
	}
}

func TestFundirNoMesmoArquivo(t *testing.T) {
	x := `<Conciliation><Header><ReferenceDate>20261116</ReferenceDate><StoneCode>123</StoneCode></Header>
<FinancialTransactions><Transaction><Events><Captures>1</Captures></Events><AcquirerTransactionKey>N1</AcquirerTransactionKey><CapturedAmount>10.0</CapturedAmount><AccountType>2</AccountType><NumberOfInstallments>1</NumberOfInstallments>
<Installments><Installment><InstallmentNumber>1</InstallmentNumber><GrossAmount>10.0</GrossAmount><NetAmount>9.7</NetAmount><PrevisionPaymentDate>20261216</PrevisionPaymentDate></Installment></Installments></Transaction></FinancialTransactions>
<FinancialTransactionsAccounts><Transaction><AcquirerTransactionKey>N1</AcquirerTransactionKey><Installments><Installment><InstallmentNumber>1</InstallmentNumber><GrossAmount>10.0</GrossAmount><NetAmount>9.7</NetAmount><PaymentDate>20261116</PaymentDate><AdvanceRateAmount>0.1</AdvanceRateAmount><MdrAmount>0.2</MdrAmount></Installment></Installments></Transaction></FinancialTransactionsAccounts></Conciliation>`
	a, err := Adaptador{}.Ler("x", []byte(x))
	if err != nil || len(a.Transacoes) != 1 || a.Codigo != "123" {
		t.Fatalf("%v %+v", err, a)
	}
	tr := a.Transacoes[0]
	p := tr.Parcelas[0]
	if !tr.Capturada || tr.Metodo != "credito" || len(tr.Parcelas) != 1 || p.PagoEm.IsZero() || p.Previsao.Format("2006-01-02") != "2026-12-16" || !p.Antecipada || !p.TaxaAntecipacao.Equal(decimal.RequireFromString("0.1")) || !p.Taxa().Equal(decimal.RequireFromString("0.3")) {
		t.Fatalf("fundida: %+v", tr)
	}
}

func TestContratoComum(t *testing.T) {
	for _, f := range []string{"captura.xml", "liquidacao.xml"} {
		t.Run(f, func(t *testing.T) { adquirentestest.Contrato(t, Adaptador{}, "stone", adquirentestest.Ler(t, f)) })
	}
}
