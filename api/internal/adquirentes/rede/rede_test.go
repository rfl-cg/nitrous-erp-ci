package rede

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/adquirentes/adquirentestest"
)

func TestContratoComum(t *testing.T) {
	for _, f := range []string{"eevc-credito.txt", "eevc-rateio.txt", "eevd-debito.txt", "eefi-creditos.txt", "eefi-ajustes.txt"} {
		t.Run(f, func(t *testing.T) { adquirentestest.Contrato(t, Adaptador{}, "rede", adquirentestest.Ler(t, f)) })
	}
}

func TestEEVCCredito(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "eevc-credito.txt")
	if a.Codigo != "123456" || a.Layout != "EEVC-V2.01" || adquirentestest.Dia(a.DataReferencia) != "2026-11-17" || len(a.Transacoes) != 5 || len(a.Pagamentos) != 0 || len(a.Liquidacoes) != 0 {
		t.Fatalf("cabeçalho: %s %s %s %d", a.Codigo, a.Layout, adquirentestest.Dia(a.DataReferencia), len(a.Transacoes))
	}
	v := adquirentestest.Por(a, "123456-16112026-100001") // à vista; a venda rejeitada (status 37) não entra
	if !v.Capturada || v.Metodo != "credito" || v.Bandeira != "Visa" || v.Autorizacao != "A10001" || v.RefExterna != "PED-1001" || v.Cartao != "1111" || v.Terminal != "TERM0001" || v.Grupo != "123456-100001" || !v.Bruto.Equal(decimal.RequireFromString("100")) {
		t.Fatalf("à vista: %+v", v)
	}
	if v.CapturadaEm.Format("2006-01-02 15:04") != "2026-11-16 10:15" {
		t.Fatalf("captura: %v", v.CapturadaEm)
	}
	if p := v.Parcelas[0]; p.Numero != 1 || !p.Bruto.Equal(decimal.RequireFromString("100")) || !p.Liquido.Equal(decimal.RequireFromString("98")) || !p.TaxaMDR.Equal(decimal.RequireFromString("2")) || adquirentestest.Dia(p.Previsao) != "2026-12-16" || !p.PagoEm.IsZero() {
		t.Fatalf("parcela à vista: %+v", p)
	}
	if adquirentestest.Por(a, "123456-16112026-100009").Chave != "" {
		t.Fatal("venda rejeitada não deve entrar")
	}
	pc := adquirentestest.Por(a, "123456-16112026-100002")
	if pc.NumParcelas != 3 || len(pc.Parcelas) != 3 || pc.Bandeira != "Mastercard" || !pc.Bruto.Equal(decimal.RequireFromString("300")) || pc.Grupo != "123456-100002" {
		t.Fatalf("parcelada: %+v", pc)
	}
	datas := []string{"2026-12-16", "2027-01-15", "2027-02-15"}
	for i, p := range pc.Parcelas {
		if p.Numero != i+1 || !p.Bruto.Equal(decimal.RequireFromString("100")) || !p.Liquido.Equal(decimal.RequireFromString("96.5")) || !p.TaxaMDR.Equal(decimal.RequireFromString("3.5")) || adquirentestest.Dia(p.Previsao) != datas[i] {
			t.Fatalf("parcela %d: %+v", i+1, p)
		}
	}
	e1 := adquirentestest.Por(a, "123456-16112026-100003") // e-commerce: 120,00 de 200,00 do RV, desconto de 6,00 rateado
	if e1.Bandeira != "Elo" || e1.RefExterna != "LOJA-2003" || !e1.Parcelas[0].Liquido.Equal(decimal.RequireFromString("116.40")) || !e1.Parcelas[0].TaxaMDR.Equal(decimal.RequireFromString("3.60")) || adquirentestest.Dia(e1.Parcelas[0].Previsao) != "2026-12-16" {
		t.Fatalf("e-commerce: %+v", e1)
	}
	e2 := adquirentestest.Por(a, "123456-16112026-100004")
	if !e2.Parcelas[0].Liquido.Equal(decimal.RequireFromString("77.60")) {
		t.Fatalf("e-commerce 2: %+v", e2.Parcelas)
	}
	ep := adquirentestest.Por(a, "123456-16112026-100005") // e-commerce parcelado em 2x
	if ep.NumParcelas != 2 || len(ep.Parcelas) != 2 || !ep.Parcelas[1].Liquido.Equal(decimal.RequireFromString("97")) || adquirentestest.Dia(ep.Parcelas[1].Previsao) != "2027-01-15" || ep.Bandeira != "Visa" {
		t.Fatalf("e-commerce parcelado: %+v", ep)
	}
}

// O e-commerce não traz o líquido: o desconto do RV é rateado pelo valor de cada venda e os centavos que sobram ficam com a última, de modo que
// os líquidos somam exatamente o líquido do RV (99,00): 0,33 + 0,33 + 0,34 de desconto.
func TestEEVCRateioFechaOLiquidoDoRV(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "eevc-rateio.txt")
	if len(a.Transacoes) != 3 {
		t.Fatalf("vendas: %d", len(a.Transacoes))
	}
	liq, taxa := decimal.Zero, decimal.Zero
	for _, v := range a.Transacoes {
		liq, taxa = liq.Add(v.Parcelas[0].Liquido), taxa.Add(v.Parcelas[0].TaxaMDR)
	}
	if !liq.Equal(decimal.RequireFromString("99")) || !taxa.Equal(decimal.RequireFromString("1")) {
		t.Fatalf("líquido %s e taxa %s: deveriam fechar o RV (99,00 e 1,00)", liq, taxa)
	}
	if u := a.Transacoes[2].Parcelas[0]; !u.TaxaMDR.Equal(decimal.RequireFromString("0.34")) || !u.Liquido.Equal(decimal.RequireFromString("33.00")) {
		t.Fatalf("a última fica com os centavos: %+v", u)
	}
}

func TestEEVDDebito(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "eevd-debito.txt")
	if a.Codigo != "123456" || a.Layout != "EEVD-V1.04" || adquirentestest.Dia(a.DataReferencia) != "2026-11-17" || len(a.Transacoes) != 1 {
		t.Fatalf("arquivo: %+v", a)
	}
	v := adquirentestest.Por(a, "123456-16112026-200001") // a segunda venda tem status 02 (rejeitada)
	if v.Metodo != "debito" || v.Bandeira != "Visa Electron" || v.Grupo != "123456-200001" || v.Cartao != "0003" || v.Terminal != "TERM0002" || !v.Bruto.Equal(decimal.RequireFromString("50")) {
		t.Fatalf("débito: %+v", v)
	}
	if p := v.Parcelas[0]; !p.Liquido.Equal(decimal.RequireFromString("49.50")) || !p.TaxaMDR.Equal(decimal.RequireFromString("0.50")) || adquirentestest.Dia(p.Previsao) != "2026-11-17" {
		t.Fatalf("parcela: %+v", p)
	}
}

func TestEEFICreditos(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "eefi-creditos.txt")
	if a.Layout != "EEFI-3.01" || a.Codigo != "123456" || adquirentestest.Dia(a.DataReferencia) != "2026-12-15" || len(a.Transacoes) != 0 || len(a.Pagamentos) != 2 || len(a.Liquidacoes) != 4 {
		t.Fatalf("arquivo: %s %d transações, %d pagamentos, %d liquidações", a.Layout, len(a.Transacoes), len(a.Pagamentos), len(a.Liquidacoes))
	}
	norm, rav := a.Pagamentos[0], a.Pagamentos[1]
	if !norm.Valor.Equal(decimal.RequireFromString("388.50")) || adquirentestest.Dia(norm.Data) != "2026-12-16" || norm.Banco != "341" || norm.Agencia != "1234" || norm.Conta != "56789" || strings.HasPrefix(norm.Chave, "rav-") {
		t.Fatalf("depósito do dia: %+v", norm)
	}
	if !rav.Valor.Equal(decimal.RequireFromString("96")) || !strings.HasPrefix(rav.Chave, "rav-") {
		t.Fatalf("depósito da antecipação: %+v", rav)
	}
	achar := func(grupo string, n int) adquirentes.Liquidacao {
		for _, l := range a.Liquidacoes {
			if l.Grupo == grupo && l.Numero == n {
				return l
			}
		}
		return adquirentes.Liquidacao{}
	}
	if l := achar("123456-100001", 1); adquirentestest.Dia(l.Data) != "2026-12-16" || l.PagamentoChave != norm.Chave || l.Antecipada {
		t.Fatalf("liquidação à vista: %+v", l)
	}
	if l := achar("123456-100002", 1); l.PagamentoChave != norm.Chave {
		t.Fatalf("1ª parcela do parcelado: %+v", l)
	}
	if l := achar("123456-100004", 1); !l.Antecipada || l.PagamentoChave != rav.Chave {
		t.Fatalf("antecipação: %+v", l)
	}
}

func TestEEFIAjustes(t *testing.T) {
	a := adquirentestest.LerArquivo(t, Adaptador{}, "eefi-ajustes.txt")
	if len(a.Pagamentos) != 0 || len(a.Liquidacoes) != 0 || len(a.Transacoes) != 3 { // o débito sem NSU, o desagendamento e a tarifa ficam de fora
		t.Fatalf("arquivo: %d transações", len(a.Transacoes))
	}
	c := adquirentestest.Por(a, "123456-16112026-200001") // cancelamento no débito, via banco
	if c.Capturada || len(c.Parcelas) != 0 || len(c.Eventos) != 1 {
		t.Fatalf("cancelamento: %+v", c)
	}
	if e := c.Eventos[0]; e.Tipo != adquirentes.EvCancelamento || !e.Valor.Equal(decimal.RequireFromString("50")) || !e.Cobrado.Equal(decimal.RequireFromString("50")) || adquirentestest.Dia(e.Data) != "2026-12-16" || !e.Cobranca.IsZero() || e.Chave != "od-11-32" {
		t.Fatalf("evento: %+v", e)
	}
	v := adquirentestest.Por(a, "123456-16112026-100001") // chargeback e reversão
	if len(v.Eventos) != 2 || v.Eventos[0].Tipo != adquirentes.EvChargeback || v.Eventos[1].Tipo != adquirentes.EvChargebackReemb || !v.Eventos[0].Valor.Equal(decimal.RequireFromString("100")) || !v.Eventos[1].Valor.Equal(decimal.RequireFromString("100")) {
		t.Fatalf("chargeback: %+v", v.Eventos)
	}
	n := adquirentestest.Por(a, "123456-16112026-100002") // ajuste Net: o débito sai dos créditos futuros
	if len(n.Eventos) != 1 || n.Eventos[0].Tipo != adquirentes.EvCancelamento || adquirentestest.Dia(n.Eventos[0].Cobranca) != "2026-12-16" || !n.Eventos[0].Cobrado.Equal(decimal.RequireFromString("100")) {
		t.Fatalf("Net: %+v", n.Eventos)
	}
}

// ---- recusas e formatos

func linhasDe(b []byte) []string {
	return strings.Split(strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), "\n")
}

func juntar(l []string) []byte { return []byte(strings.Join(l, "\n") + "\n") }

// emitir junta as linhas e põe no trailer a quantidade certa de registros, para o teste mexer só no que quer mexer.
func emitir(l []string, ini, fim int) []byte {
	out := append([]string{}, l...)
	last := len(out) - 1
	tr := out[last]
	out[last] = tr[:ini-1] + fmt.Sprintf("%0*d", fim-ini+1, len(out)) + tr[fim:]
	return juntar(out)
}

func emitirEEVD(l []string) []byte {
	out := append([]string{}, l...)
	c := strings.Split(out[len(out)-1], ",")
	c[10] = fmt.Sprintf("%06d", len(out))
	out[len(out)-1] = strings.Join(c, ",")
	return juntar(out)
}

// ROB-117: a data de crédito é lida uma vez só, com a regra da Cielo («00000000» e «01011001» = «ainda não enviado», sem data); data
// realmente inválida (31/13/9999, ano antes de 2000) continua recusando o arquivo inteiro.
func TestEEVCDataDeCredito(t *testing.T) {
	vc := linhasDe(adquirentestest.Ler(t, "eevc-credito.txt"))
	troca := func(prefixo, de, para string, vezes int) []string {
		out := append([]string{}, vc...)
		achou := 0
		for i, l := range out {
			if strings.HasPrefix(l, prefixo) && strings.Contains(l, de) && achou < vezes {
				out[i] = strings.Replace(l, de, para, 1)
				achou++
			}
		}
		if achou != vezes {
			t.Fatalf("troca %s %q: %d linhas", prefixo, de, achou)
		}
		return out
	}
	// RV do à vista (006 do NSU 100001) sem data: a parcela fica sem previsão, o arquivo é lido.
	for _, sem := range []string{"01011001", "00000000"} {
		a, err := Adaptador{}.Ler("x.txt", emitir(troca("006", "16122026", sem, 1), 8, 13))
		if err != nil {
			t.Fatalf("RV com %s deveria ler: %v", sem, err)
		}
		if p := adquirentestest.Por(a, "123456-16112026-100001").Parcelas[0]; !p.Previsao.IsZero() {
			t.Fatalf("RV com %s: previsão deveria ser zero e é %v", sem, p.Previsao)
		}
		if p := adquirentestest.Por(a, "123456-16112026-100002").Parcelas[0]; adquirentestest.Dia(p.Previsao) != "2026-12-16" {
			t.Fatalf("o outro RV não muda: %v", p.Previsao)
		}
	}
	// Parcela 1 do RV parcelado (014) sem data: só ela fica sem previsão.
	a, err := Adaptador{}.Ler("x.txt", emitir(troca("014", "16122026", "01011001", 1), 8, 13))
	if err != nil {
		t.Fatalf("014 com 01011001 deveria ler: %v", err)
	}
	ps := adquirentestest.Por(a, "123456-16112026-100002").Parcelas
	if len(ps) != 3 || !ps[0].Previsao.IsZero() || adquirentestest.Dia(ps[1].Previsao) != "2027-01-15" {
		t.Fatalf("parcelas: %+v", ps)
	}
	// Data realmente inválida continua recusando, no RV e na parcela.
	for nome, arq := range map[string][]string{
		"RV 31139999":    troca("006", "16122026", "31139999", 1),
		"014 31139999":   troca("014", "16122026", "31139999", 1),
		"RV ano 1999":    troca("006", "16122026", "01011999", 1),
		"014 30/02/2026": troca("014", "16122026", "30022026", 1),
	} {
		if _, err := (Adaptador{}).Ler("x.txt", emitir(arq, 8, 13)); err == nil || !strings.Contains(err.Error(), "data de crédito inválido") {
			t.Errorf("%s: deveria recusar por data de crédito inválida, deu %v", nome, err)
		}
	}
}

// ROB-117: no EEVD (débito) a data de crédito do RV (registro 01) também é lida uma vez só; «01011001» vale «sem data», como «00000000».
func TestEEVDDataDeCredito(t *testing.T) {
	vd := linhasDe(adquirentestest.Ler(t, "eevd-debito.txt"))
	troca := func(prefixo, de, para string) []string {
		out := append([]string{}, vd...)
		for i, l := range out {
			if strings.HasPrefix(l, prefixo) {
				out[i] = strings.Replace(l, de, para, 1)
			}
		}
		return out
	}
	chave := func(a *adquirentes.Arquivo) adquirentes.Parcela { return a.Transacoes[0].Parcelas[0] }
	for _, sem := range []string{"01011001", "00000000"} {
		// CV sem data cai na do RV; RV e CV sem data: sem previsão.
		a, err := Adaptador{}.Ler("x", emitirEEVD(troca("05,000123456,000200001,16112026,000000000005000", ",17112026,", ","+sem+",")))
		if err != nil {
			t.Fatalf("CV com %s deveria ler: %v", sem, err)
		}
		if got := adquirentestest.Dia(chave(a).Previsao); got != "2026-11-17" {
			t.Errorf("CV com %s deveria usar a data do RV, deu %v", sem, got)
		}
		tudo := troca("05", ",17112026,", ","+sem+",")
		for i, l := range tudo {
			if strings.HasPrefix(l, "01") {
				tudo[i] = strings.Replace(l, ",17112026,", ","+sem+",", 1)
			}
		}
		a, err = Adaptador{}.Ler("x", emitirEEVD(tudo))
		if err != nil {
			t.Fatalf("RV e CV com %s deveriam ler: %v", sem, err)
		}
		if !chave(a).Previsao.IsZero() {
			t.Errorf("RV e CV com %s: previsão deveria ser zero, deu %v", sem, chave(a).Previsao)
		}
	}
	if _, err := (Adaptador{}).Ler("x", emitirEEVD(troca("01", ",17112026,", ",31139999,"))); err == nil || !strings.Contains(err.Error(), "data de crédito inválido") {
		t.Errorf("RV com data inválida deveria recusar, deu %v", err)
	}
}

func TestRecusas(t *testing.T) {
	vc, vd, ef := linhasDe(adquirentestest.Ler(t, "eevc-credito.txt")), linhasDe(adquirentestest.Ler(t, "eevd-debito.txt")), linhasDe(adquirentestest.Ler(t, "eefi-creditos.txt"))
	troca := func(l []string, i int, de, para string) []string {
		out := append([]string{}, l...)
		if !strings.Contains(out[i], de) {
			t.Fatalf("linha %d não tem %q", i, de)
		}
		out[i] = strings.Replace(out[i], de, para, 1)
		return out
	}
	corta := func(l []string, i, n int) []string {
		out := append([]string{}, l...)
		out[i] = out[i][:n]
		return out
	}
	sem := func(l []string, i int) []string { return append(append([]string{}, l[:i]...), l[i+1:]...) }
	depois := func(l []string, i int, nova string) []string {
		return append(append(append([]string{}, l[:i+1]...), nova), l[i+1:]...)
	}
	indice := func(l []string, prefixo string) int {
		for i, x := range l {
			if strings.HasPrefix(x, prefixo) {
				return i
			}
		}
		t.Fatalf("sem registro %s", prefixo)
		return -1
	}
	rv1, cv1, cv012, p14, ec := indice(vc, "006"), indice(vc, "008"), indice(vc, "012"), indice(vc, "014"), indice(vc, "034")
	c034, c036, t037 := indice(ef, "034"), indice(ef, "036"), indice(ef, "037")
	ultV, ultF := len(vc)-1, len(ef)-1
	cp := func(l []string, i int, de, para string) string { return strings.Replace(l[i], de, para, 1) }

	casos := map[string]struct {
		arq   []byte
		texto string
	}{
		"EEVC versão desconhecida":    {emitir(troca(vc, 0, "V2.01", "V3.02"), 8, 13), "versão V3.02"},
		"EEVD versão desconhecida":    {emitirEEVD(troca(vd, 0, "V1.04", "V2.00")), "versão V2.00"},
		"EEFI versão desconhecida":    {emitir(troca(ef, 0, "3.01", "4.00"), 8, 13), "versão 4.00"},
		"EEVC sem trailer":            {juntar(vc[:ultV]), "registro final"},
		"EEVC contagem errada":        {juntar(troca(vc, ultV, fmt.Sprintf("%06d", len(vc)), fmt.Sprintf("%06d", len(vc)+1))), "quantidade de registros"},
		"EEVD contagem errada":        {juntar(troca(vd, len(vd)-1, fmt.Sprintf("%06d", len(vd)), "000099")), "quantidade de registros"},
		"EEFI contagem errada":        {juntar(troca(ef, ultF, fmt.Sprintf("%06d", len(ef)), "000003")), "quantidade de registros"},
		"EEFI sem trailer":            {juntar(ef[:ultF]), "registro final"},
		"RV cortado":                  {emitir(corta(vc, rv1, 130), 8, 13), "incompleto"},
		"CV rotativo cortado":         {emitir(corta(vc, cv1, 217), 8, 13), "incompleto"},
		"CV parcelado cortado":        {emitir(corta(vc, cv012, 249), 8, 13), "incompleto"},
		"parcela do RV cortada":       {emitir(corta(vc, p14, 91), 8, 13), "incompleto"},
		"CV e-commerce cortado":       {emitir(corta(vc, ec, 77), 8, 13), "incompleto"},
		"cabeçalho EEVC cortado":      {emitir(corta(vc, 0, 100), 8, 13), "incompleto"},
		"crédito EEFI cortado":        {emitir(corta(ef, c034, 139), 8, 13), "incompleto"},
		"antecipação EEFI cortada":    {emitir(corta(ef, c036, 150), 8, 13), "incompleto"},
		"totalizador EEFI cortado":    {emitir(corta(ef, t037, 93), 8, 13), "incompleto"},
		"valor com letra":             {emitir(troca(vc, cv1, "000000000010000", "00000000001X000"), 8, 13), "inválido"},
		"data inválida":               {emitir(troca(vc, rv1, "16122026", "31132026"), 8, 13), "inválido"},
		"RV repetido com outro valor": {emitir(depois(vc, rv1, cp(vc, rv1, "000000000009800", "000000000009700")), 8, 13), "duas vezes"},
		"mesmo NSU com outro valor":   {emitir(depois(vc, cv1, cp(vc, cv1, "000000000010000", "000000000020000")), 8, 13), "mesmo NSU"},
		"venda sem o RV":              {emitir(sem(vc, rv1), 8, 13), "resumo de vendas"},
		"parcelado sem parcelas":      {emitir(troca(vc, cv012, "000003000000000", "000000000000000"), 8, 13), ""},
		"crédito pago em dias outros": {emitir(depois(ef, c034, cp(ef, c034, "16122026", "17122026")), 8, 13), "duas vezes"},
		"depósito repetido":           {emitir(depois(ef, t037, cp(ef, t037, "000000000038850", "000000000038800")), 8, 13), "duas vezes"},
		"outra adquirente":            {emitir(troca(vc, 0, "Rede", "Alfa"), 8, 13), "Extrato Eletrônico da Rede"},
		"texto qualquer":              {[]byte("isto não é um extrato\n"), "Extrato Eletrônico da Rede"},
	}
	delete(casos, "parcelado sem parcelas") // o número de parcelas é a coluna 87-88; coberto abaixo
	for nome, c := range casos {
		t.Run(nome, func(t *testing.T) {
			_, err := Adaptador{}.Ler("x.txt", c.arq)
			if err == nil {
				t.Fatal("deveria recusar")
			}
			if !strings.Contains(err.Error(), c.texto) {
				t.Fatalf("erro %q não menciona %q", err, c.texto)
			}
		})
	}
	// o registro 012 sem número de parcelas
	zeroParc := append([]string{}, vc...)
	zeroParc[cv012] = zeroParc[cv012][:86] + "00" + zeroParc[cv012][88:]
	if _, err := (Adaptador{}).Ler("x", emitir(zeroParc, 8, 13)); err == nil || !strings.Contains(err.Error(), "parcelas") {
		t.Fatalf("012 sem parcelas: %v", err)
	}
	// EEVD: colunas a menos e venda sem o RV
	vd5, vd1 := indice(vd, "05"), indice(vd, "01")
	cortado := append([]string{}, vd...)
	cortado[vd5] = strings.Join(strings.Split(vd[vd5], ",")[:12], ",")
	if _, err := (Adaptador{}).Ler("x", emitirEEVD(cortado)); err == nil || !strings.Contains(err.Error(), "incompleto") {
		t.Fatalf("EEVD cortado: %v", err)
	}
	if _, err := (Adaptador{}).Ler("x", emitirEEVD(troca(vd, vd1, "000200001", "000200009"))); err == nil || !strings.Contains(err.Error(), "resumo de vendas") {
		t.Fatalf("EEVD venda sem o RV: %v", err)
	}
}

func TestFormatos(t *testing.T) {
	puro := adquirentestest.Ler(t, "eevc-credito.txt")
	base := lerArqBytes(t, puro)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(puro)
	zw.Close()
	crlf := []byte(strings.ReplaceAll(string(puro), "\n", "\r\n"))
	bom := append([]byte("\xef\xbb\xbf"), puro...)
	// regravado em UTF-8 com acento no cabeçalho: as posições seguem valendo (a leitura conta bytes de ISO-8859-1)
	utf := []byte(strings.Replace(string(puro), "Extrato Eletronico de Vendas", "Extrato Eletrônico de Vendas", 1))
	for nome, b := range map[string][]byte{"gzip": buf.Bytes(), "CRLF": crlf, "BOM": bom, "UTF-8 com acento": utf} {
		x := lerArqBytes(t, b)
		if len(x.Transacoes) != len(base.Transacoes) || x.Codigo != base.Codigo || x.Layout != base.Layout {
			t.Fatalf("%s: lido diferente", nome)
		}
		for i := range x.Transacoes {
			if x.Transacoes[i].Chave != base.Transacoes[i].Chave || !x.Transacoes[i].Bruto.Equal(base.Transacoes[i].Bruto) {
				t.Fatalf("%s: venda %d diferente", nome, i)
			}
		}
	}
}

func lerArqBytes(t *testing.T, b []byte) *adquirentes.Arquivo {
	t.Helper()
	a, err := Adaptador{}.Ler("x", b)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
