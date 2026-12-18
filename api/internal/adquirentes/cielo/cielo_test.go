package cielo

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/adquirentes/adquirentestest"
)

func por(a *adquirentes.Arquivo, chave string) adquirentes.Transacao {
	for _, t := range a.Transacoes {
		if t.Chave == chave {
			return t
		}
	}
	return adquirentes.Transacao{}
}

func TestContratoComum(t *testing.T) {
	for _, f := range []string{"captura-03.txt", "liquidacao-04.txt", "ajustes-04.txt", "antecipacao-04.txt"} {
		t.Run(f, func(t *testing.T) { adquirentestest.Contrato(t, Adaptador{}, "cielo", adquirentestest.Ler(t, f)) })
	}
}

func TestCapturaPrevisao(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "captura-03.txt")
	if a.Codigo != "1234567890" || a.Layout != "15-03" || a.DataReferencia.Format("2006-01-02") != "2026-11-16" || len(a.Transacoes) != 3 || len(a.Pagamentos) != 0 {
		t.Fatalf("cabeçalho: %+v (%d transações)", a, len(a.Transacoes))
	}
	v := por(a, "2026111600000000000001") // à vista
	if !v.Capturada || v.Metodo != "credito" || v.Bandeira != "Visa" || v.Autorizacao != "A10001" || v.RefExterna != "PED-1001" || v.NumParcelas != 1 || !v.Bruto.Equal(decimal.RequireFromString("100")) || v.Cartao != "1111" {
		t.Fatalf("à vista: %+v", v)
	}
	if v.CapturadaEm.Format("2006-01-02 15:04") != "2026-11-16 10:15" {
		t.Fatalf("captura: %v", v.CapturadaEm)
	}
	p := v.Parcelas[0]
	if p.Numero != 1 || !p.Bruto.Equal(decimal.RequireFromString("100")) || !p.Liquido.Equal(decimal.RequireFromString("98")) || !p.TaxaMDR.Equal(decimal.RequireFromString("2")) || !p.TaxaAntecipacao.IsZero() || p.Previsao.Format("2006-01-02") != "2026-12-16" || !p.PagoEm.IsZero() || p.Antecipada {
		t.Fatalf("parcela à vista: %+v", p)
	}
	pc := por(a, "2026111600000000000002") // parcelada, 3 registros E juntos
	if pc.NumParcelas != 3 || len(pc.Parcelas) != 3 || pc.Bandeira != "Mastercard" || !pc.Bruto.Equal(decimal.RequireFromString("300")) || pc.Metodo != "credito" {
		t.Fatalf("parcelada: %+v", pc)
	}
	if p2 := pc.Parcelas[1]; p2.Numero != 2 || !p2.Liquido.Equal(decimal.RequireFromString("96.50")) || !p2.TaxaMDR.Equal(decimal.RequireFromString("3.50")) || p2.Previsao.Format("2006-01-02") != "2027-01-15" {
		t.Fatalf("parcela 2: %+v", p2)
	}
	db := por(a, "2026111600000000000003")
	if db.Metodo != "debito" || db.Bandeira != "Elo" || !db.Parcelas[0].Liquido.Equal(decimal.RequireFromString("49.50")) || db.Parcelas[0].Previsao.Format("2006-01-02") != "2026-11-17" {
		t.Fatalf("débito: %+v", db)
	}
}

func TestLiquidacaoPagamento(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "liquidacao-04.txt")
	if a.Layout != "15-04" || len(a.Transacoes) != 3 || len(a.Pagamentos) != 3 {
		t.Fatalf("arquivo: %s %d %d", a.Layout, len(a.Transacoes), len(a.Pagamentos))
	}
	v := por(a, "2026111600000000000001").Parcelas[0]
	if v.PagoEm.Format("2006-01-02") != "2026-12-16" || v.PagamentoChave == "" || v.Previsao.Format("2006-01-02") != "2026-12-16" {
		t.Fatalf("à vista paga: %+v", v)
	}
	if p := por(a, "2026111600000000000002"); len(p.Parcelas) != 1 || p.Parcelas[0].Numero != 1 || p.Parcelas[0].PagoEm.IsZero() {
		t.Fatalf("1ª parcela paga: %+v", p)
	}
	var visa adquirentes.Pagamento
	for _, p := range a.Pagamentos {
		if strings.HasPrefix(p.Carteira, "Visa") {
			visa = p
		}
	}
	if visa.Carteira != "Visa Crédito" || !visa.Valor.Equal(decimal.RequireFromString("98")) || visa.Data.Format("2006-01-02") != "2026-12-16" || visa.Banco != "0341" || visa.Agencia != "01234" || visa.Conta != "000000000000000567891" {
		t.Fatalf("pagamento: %+v", visa)
	}
	if por(a, "2026111600000000000001").Parcelas[0].PagamentoChave != visa.Chave {
		t.Fatal("a parcela deve apontar para o pagamento")
	}
}

func TestAjustes(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "ajustes-04.txt")
	if len(a.Transacoes) != 2 || len(a.Pagamentos) != 1 { // só o reembolso entra no banco; cancelamento e chargeback são débitos
		t.Fatalf("arquivo: %d transações, %d pagamentos", len(a.Transacoes), len(a.Pagamentos))
	}
	c := por(a, "2026111600000000000003") // cancelamento do débito
	if c.Capturada || len(c.Parcelas) != 0 || len(c.Eventos) != 1 {
		t.Fatalf("cancelamento: %+v", c)
	}
	e := c.Eventos[0]
	if e.Tipo != adquirentes.EvCancelamento || !e.Valor.Equal(decimal.RequireFromString("50")) || !e.Cobrado.Equal(decimal.RequireFromString("49.50")) || e.Data.Format("2006-01-02") != "2026-11-18" || e.Cobranca.Format("2006-01-02") != "2026-11-18" || e.Chave != "2026111600000000000011" {
		t.Fatalf("evento cancelamento: %+v", e)
	}
	v := por(a, "2026111600000000000001")
	if len(v.Eventos) != 2 || v.Eventos[0].Tipo != adquirentes.EvChargeback || v.Eventos[1].Tipo != adquirentes.EvChargebackReemb || !v.Eventos[0].Valor.Equal(decimal.RequireFromString("100")) {
		t.Fatalf("chargeback: %+v", v.Eventos)
	}
}

func TestAntecipacao(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "antecipacao-04.txt")
	if len(a.Transacoes) != 1 || len(a.Pagamentos) != 1 {
		t.Fatalf("arquivo: %d %d", len(a.Transacoes), len(a.Pagamentos))
	}
	p := a.Transacoes[0].Parcelas[0]
	if p.Numero != 2 || !p.Antecipada || !p.Liquido.Equal(decimal.RequireFromString("94.80")) || !p.TaxaMDR.Equal(decimal.RequireFromString("3.50")) || !p.TaxaAntecipacao.Equal(decimal.RequireFromString("1.70")) ||
		p.OriginalEm.Format("2006-01-02") != "2027-01-15" || p.PagoEm.Format("2006-01-02") != "2026-11-18" || p.TaxaUnica {
		t.Fatalf("parcela antecipada: %+v", p)
	}
}

func TestLinhasCRLFeLF(t *testing.T) {
	b := adquirentestest.Ler(t, "captura-03.txt")
	lf := bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	x, err := Adaptador{}.Ler("a", lf)
	if err != nil || len(x.Transacoes) != 3 {
		t.Fatalf("LF: %v", err)
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(b)
	zw.Close()
	if y, err := (Adaptador{}).Ler("a.gz", buf.Bytes()); err != nil || len(y.Transacoes) != 3 {
		t.Fatalf("gzip: %v", err)
	}
}

func TestRecusas(t *testing.T) {
	b := adquirentestest.Ler(t, "captura-03.txt")
	linhas := strings.Split(strings.ReplaceAll(strings.TrimRight(string(b), "\r\n"), "\r\n", "\n"), "\n") // o git guarda os arquivos com LF
	juntar := func(l []string) []byte { return []byte(strings.Join(l, "\r\n") + "\r\n") }
	cab := linhas[0]
	casos := map[string]struct {
		arq   []byte
		texto string
	}{
		"versão 14":                       {juntar(append([]string{cab[:70] + "014" + cab[73:]}, linhas[1:]...)), "versão 14"},
		"saldo em aberto":                 {juntar(append([]string{cab[:47] + "09" + cab[49:]}, linhas[1:]...)), "saldo em aberto"},
		"sem totalizador":                 {juntar(linhas[:len(linhas)-1]), "incompleto"},
		"registro cortado":                {juntar(append(append([]string{}, linhas[:3]...), append([]string{linhas[3][:200]}, linhas[4:]...)...)), "incompleto"},
		"totalizador errado":              {juntar(append(append([]string{}, linhas[:len(linhas)-2]...), linhas[len(linhas)-1])), "totalizador"},
		"D cortado antes da data":         {juntar(append([]string{linhas[0], linhas[1][:260]}, linhas[2:]...)), "incompleto"},
		"mesma UR com valores diferentes": {juntar(append([]string{linhas[0], linhas[1], trocarLiquido(linhas[1])}, linhas[2:]...)), "duas vezes"},
		"outra adquirente":                {juntar(append([]string{cab[:42] + "OUTRA" + cab[47:]}, linhas[1:]...)), "Extrato Eletrônico da Cielo"},
	}
	for nome, c := range casos {
		_, err := Adaptador{}.Ler("x", c.arq)
		if err == nil || !strings.Contains(err.Error(), c.texto) {
			t.Errorf("%s: erro %v, esperado conter %q", nome, err, c.texto)
		}
	}
}

// trocarLiquido devolve o registro D com o valor líquido diferente (posições 101 a 113).
func trocarLiquido(l string) string { return l[:100] + "0000000000001" + l[113:] }

func TestURReenviadaPodeSubstituir(t *testing.T) {
	b := adquirentestest.Ler(t, "captura-03.txt")
	linhas := strings.Split(strings.ReplaceAll(strings.TrimRight(string(b), "\r\n"), "\r\n", "\n"), "\n") // o git guarda os arquivos com LF
	reenvio := trocarLiquido(linhas[1])
	reenvio = reenvio[:302] + "S" + reenvio[303:] // indicativo de reenvio de pagamento
	// o totalizador conta só os E, então acrescentar um D não o invalida
	arq := strings.Join(append([]string{linhas[0], linhas[1], reenvio}, linhas[2:]...), "\r\n") + "\r\n"
	if _, err := (Adaptador{}).Ler("x", []byte(arq)); err != nil {
		t.Fatalf("reenvio com indicativo S deveria valer: %v", err)
	}
	igual := strings.Join(append([]string{linhas[0], linhas[1], linhas[1]}, linhas[2:]...), "\r\n") + "\r\n"
	if _, err := (Adaptador{}).Ler("x", []byte(igual)); err != nil {
		t.Fatalf("D repetido idêntico não é conflito: %v", err)
	}
}
