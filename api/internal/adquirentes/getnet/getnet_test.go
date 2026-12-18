package getnet

import (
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

const (
	nsuVista = "123456789-16112026-100001"
	nsuParc  = "123456789-16112026-100002"
	nsuCanc  = "123456789-16112026-100003"
	nsuDeb   = "123456789-16112026-200001"
)

func TestContratoComum(t *testing.T) {
	for _, f := range []string{"extrato-vendas.txt", "extrato-pagamento-analitico.txt", "extrato-consolidado.txt", "extrato-ajustes.txt"} {
		t.Run(f, func(t *testing.T) { adquirentestest.Contrato(t, Adaptador{}, "getnet", adquirentestest.Ler(t, f)) })
	}
}

func TestVendasPrevistas(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "extrato-vendas.txt")
	if a.Codigo != "123456789" || a.Layout != "V10" || adquirentestest.Dia(a.DataReferencia) != "2026-11-17" || len(a.Transacoes) != 4 || len(a.Pagamentos) != 0 || len(a.Liquidacoes) != 0 {
		t.Fatalf("cabeçalho: %s %s %s %d", a.Codigo, a.Layout, adquirentestest.Dia(a.DataReferencia), len(a.Transacoes))
	}
	v := por(a, nsuVista)
	if !v.Capturada || v.Metodo != "credito" || v.Bandeira != "Visa" || v.Autorizacao != "A10001" || v.RefExterna != "PED-1001" || v.Cartao != "1111" ||
		v.Terminal != "TERM0001" || v.Grupo != "123456789-100001" || !v.Bruto.Equal(decimal.RequireFromString("100")) || v.NumParcelas != 1 || len(v.Parcelas) != 1 {
		t.Fatalf("à vista: %+v", v)
	}
	p := v.Parcelas[0]
	if !p.Bruto.Equal(decimal.RequireFromString("100")) || !p.Liquido.Equal(decimal.RequireFromString("98")) || !p.TaxaMDR.Equal(decimal.RequireFromString("2")) || !p.TaxaAntecipacao.IsZero() || adquirentestest.Dia(p.Previsao) != "2026-12-16" || !p.PagoEm.IsZero() {
		t.Fatalf("parcela à vista: %+v", p)
	}
	// parcelado: uma linha de CV por parcela, no mesmo RV; o bruto da venda é a soma
	pc := por(a, nsuParc)
	if pc.NumParcelas != 3 || len(pc.Parcelas) != 3 || !pc.Bruto.Equal(decimal.RequireFromString("300")) || pc.Bandeira != "Mastercard" || pc.Grupo != "123456789-100002" {
		t.Fatalf("parcelado: %+v", pc)
	}
	for i, prev := range []string{"2026-12-16", "2027-01-15", "2027-02-16"} {
		if pc.Parcelas[i].Numero != i+1 || adquirentestest.Dia(pc.Parcelas[i].Previsao) != prev || !pc.Parcelas[i].Taxa().Equal(decimal.RequireFromString("3")) {
			t.Fatalf("parcela %d: %+v", i+1, pc.Parcelas[i])
		}
	}
	deb := por(a, nsuDeb)
	if deb.Metodo != "debito" || deb.Bandeira != "Visa Electron" || !deb.Parcelas[0].Liquido.Equal(decimal.RequireFromString("49.5")) || adquirentestest.Dia(deb.Parcelas[0].Previsao) != "2026-11-18" {
		t.Fatalf("débito: %+v", deb)
	}
}

func TestPagamentoAnalitico(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "extrato-pagamento-analitico.txt")
	if len(a.Transacoes) != 2 || len(a.Pagamentos) != 1 || len(a.Liquidacoes) != 2 {
		t.Fatalf("contagens: %d %d %d", len(a.Transacoes), len(a.Pagamentos), len(a.Liquidacoes))
	}
	pg := a.Pagamentos[0]
	if !pg.Valor.Equal(decimal.RequireFromString("195")) || adquirentestest.Dia(pg.Data) != "2026-12-16" || pg.Banco != "33" || pg.Agencia != "1234" || pg.Conta != "1234567" || pg.Chave != "pg-123456789-16122026-33-1234-1234567" {
		t.Fatalf("depósito: %+v", pg)
	}
	for _, nsu := range []string{nsuVista, nsuParc} {
		p := por(a, nsu).Parcelas[0]
		if adquirentestest.Dia(p.PagoEm) != "2026-12-16" || p.PagamentoChave != pg.Chave || p.Antecipada {
			t.Fatalf("%s: %+v", nsu, p)
		}
	}
	// só a parcela 1 do plano veio: o bruto é estimado pela média (300) e a 1ª parcela é a única gravada
	if pc := por(a, nsuParc); !pc.Bruto.Equal(decimal.RequireFromString("300")) || len(pc.Parcelas) != 1 || pc.NumParcelas != 3 {
		t.Fatalf("parcelado só com a parcela 1: %+v", pc)
	}
}

func TestConsolidadoELiquidacaoPorRV(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "extrato-consolidado.txt")
	if len(a.Transacoes) != 0 || len(a.Liquidacoes) != 3 || len(a.Pagamentos) != 2 {
		t.Fatalf("contagens: %d %d %d", len(a.Transacoes), len(a.Liquidacoes), len(a.Pagamentos))
	}
	l := a.Liquidacoes
	if l[0].Grupo != "123456789-100001" || l[0].Numero != 1 || l[0].Antecipada || adquirentestest.Dia(l[0].Data) != "2026-12-16" {
		t.Fatalf("RV 100001: %+v", l[0])
	}
	if l[1].Grupo != "123456789-100002" || l[1].Numero != 1 || l[1].Antecipada {
		t.Fatalf("RV 100002 parcela 1: %+v", l[1])
	}
	if l[2].Numero != 2 || !l[2].Antecipada || !l[2].Encargos.Equal(decimal.RequireFromString("1.2")) || l[2].PagamentoChave != "ac-123456789-777" || adquirentestest.Dia(l[2].Data) != "2026-12-17" {
		t.Fatalf("RV 100002 parcela 2 antecipada: %+v", l[2])
	}
	if !a.Pagamentos[0].Valor.Equal(decimal.RequireFromString("195")) || a.Pagamentos[1].Chave != "ac-123456789-777" || !a.Pagamentos[1].Valor.Equal(decimal.RequireFromString("95.8")) || adquirentestest.Dia(a.Pagamentos[1].Data) != "2026-12-17" {
		t.Fatalf("depósitos: %+v", a.Pagamentos)
	}
}

func TestAjustes(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "extrato-ajustes.txt")
	if len(a.Transacoes) != 2 || len(a.Pagamentos) != 0 || len(a.Liquidacoes) != 0 {
		t.Fatalf("contagens: %d %d %d (o RV de ajuste é débito: sem depósito nem liquidação)", len(a.Transacoes), len(a.Pagamentos), len(a.Liquidacoes))
	}
	c := por(a, nsuCanc)
	if c.Capturada || len(c.Eventos) != 1 || c.Eventos[0].Tipo != adquirentes.EvCancelamento || !c.Eventos[0].Valor.Equal(decimal.RequireFromString("120")) || !c.Eventos[0].Cobrado.Equal(decimal.RequireFromString("120")) || adquirentestest.Dia(c.Eventos[0].Cobranca) != "2026-12-17" {
		t.Fatalf("cancelamento: %+v", c)
	}
	x := por(a, nsuDeb)
	if len(x.Eventos) != 2 || x.Eventos[0].Tipo != adquirentes.EvChargeback || x.Eventos[1].Tipo != adquirentes.EvChargebackReemb || !x.Eventos[1].Valor.Equal(decimal.RequireFromString("50")) {
		t.Fatalf("chargeback e reversão: %+v", x)
	}
}

func TestRecusas(t *testing.T) {
	bom := string(adquirentestest.Ler(t, "extrato-vendas.txt"))
	casos := map[string]struct{ arq, msg string }{
		"versão antiga":    {strings.Replace(bom, "CEADM100", "CEADM080", 1), "versão 080"},
		"não é da Getnet":  {"<xml>SEGREDO</xml>", "Extrato Eletrônico da Getnet"},
		"sem trailer":      {bom[:strings.LastIndex(strings.TrimRight(bom, "\n"), "\n")] + "\n", "registro final"},
		"trailer errado":   {strings.Replace(bom, "\n9000000014", "\n9000000099", 1), "quantidade de registros"},
		"registro cortado": {cortar(bom, 2, 100), "incompleto"},
		"valor com letra":  {trocar(bom, 2, 111, "00000001XX00"), "inválido"},
	}
	for nome, c := range casos {
		if c.msg == "" {
			continue
		}
		t.Run(nome, func(t *testing.T) {
			_, err := Adaptador{}.Ler("x.txt", []byte(c.arq))
			if err == nil || !strings.Contains(err.Error(), c.msg) {
				t.Fatalf("esperava %q, veio %v", c.msg, err)
			}
			if strings.Contains(err.Error(), "SEGREDO") {
				t.Fatal("a mensagem devolveu conteúdo do arquivo")
			}
		})
	}
}

func TestTrailerComOuSemHeaderETrailer(t *testing.T) {
	bom := string(adquirentestest.Ler(t, "extrato-vendas.txt")) // 14 linhas
	for _, q := range []string{"000000014", "000000013", "000000012"} {
		if _, err := (Adaptador{}).Ler("x.txt", []byte(strings.Replace(bom, "\n9000000014", "\n9"+q, 1))); err != nil {
			t.Fatalf("trailer %s deveria valer: %v", q, err)
		}
	}
	if _, err := (Adaptador{}).Ler("x.txt", []byte(strings.Replace(bom, "\n9000000014", "\n9000000011", 1))); err == nil {
		t.Fatal("trailer 11 não vale")
	}
}

func TestRepetirOArquivoDaAsMesmasChaves(t *testing.T) {
	x, y := adquirentestest.LerArquivo(t, Adaptador{}, "extrato-vendas.txt"), adquirentestest.LerArquivo(t, Adaptador{}, "extrato-vendas.txt")
	if len(x.Transacoes) != len(y.Transacoes) {
		t.Fatal("leitura não é determinística")
	}
	for i := range x.Transacoes {
		if x.Transacoes[i].Chave != y.Transacoes[i].Chave {
			t.Fatal("chaves diferentes")
		}
	}
}

// cortar encurta a linha i (base 0) do arquivo, como num arquivo truncado.
func cortar(arq string, i, n int) string {
	ls := strings.Split(arq, "\n")
	ls[i] = ls[i][:n]
	return strings.Join(ls, "\n")
}

// trocar escreve txt na linha i, a partir da posição ini (base 1).
func trocar(arq string, i, ini int, txt string) string {
	ls := strings.Split(arq, "\n")
	ls[i] = ls[i][:ini-1] + txt + ls[i][ini-1+len(txt):]
	return strings.Join(ls, "\n")
}
