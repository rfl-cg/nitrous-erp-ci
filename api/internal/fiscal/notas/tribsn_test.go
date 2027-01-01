package notas

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal/ibscbs"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/num"
)

// X-30b: caminho rascunho -> conversão da nota -> XML da loja do Simples (CRT 1) com o gTribSN e o cAtivSN por item.

var brtTeste = time.FixedZone("BRT", -3*3600)

func cfgSimplesTeste(modo string) FiscalConfig {
	regime := 0
	return FiscalConfig{FiscalConfigDados: FiscalConfigDados{RazaoSocial: "Empresa Teste", CNPJ: "11222333000181", IE: "123456789", CRT: 1, UF: "BA", CodigoMunicipio: "2927408",
		Cidade: "Salvador", Logradouro: "Rua de Teste", Numero: "1", Bairro: "Centro", CEP: "40000000",
		IBSCBSModo: modo, IBSCBSSNPIBS: "0.5", IBSCBSSNPCBS: "1.2345", IBSCBSRegime: &regime, AtividadeSN: "01"}}
}

// itemSimplesTeste é um item de R$ 100,00 calculado (rascunho) para a data `fato`; simples=false imita o rascunho de 2026 (sem o cálculo do Simples).
func itemSimplesTeste(ordem int, cfop, atividade, fato string, simples bool) NotaItem {
	imp := CalcularItem(entrada(1, regra("102", "49")))
	imp.IBSCBS = IBSCBSItem{Situacao: "000", Classificacao: "000001", Estado: "simples", Informativo: true}
	if simples {
		imp.IBSCBS.Emite, imp.IBSCBS.DataFatoGerador = true, fato
		imp.IBSCBS.Simples = &IBSCBSSimplesItem{ReceitaBruta: "90.00", TipoReceita: 1, Base: "90.00", AliquotaIBS: "0.5", AliquotaCBS: "1.2345", ValorIBS: "0.45", ValorCBS: "1.11", Total: "1.56"}
	}
	return NotaItem{Ordem: ordem, Codigo: "1", Descricao: "Produto Teste", NCM: "61091000", CFOP: cfop, Unidade: "UN", Quantidade: "2", ValorUnit: "50", Desconto: "10.00",
		Subtotal: "100.00", Impostos: imp, AtividadeSN: atividade}
}

func notaSimplesTeste(emissao time.Time, itens ...NotaItem) NotaFiscal {
	qtd := decimal.NewFromInt(int64(len(itens)))
	return NotaFiscal{Modelo: 55, Serie: 1, Numero: 123, Status: "rascunho", NaturezaNome: "VENDA", TipoOperacao: 1, Destino: 1, Finalidade: 1, ConsumidorFinal: true, Presenca: 1, Emissao: emissao,
		Destinatario: &NotaDestinatario{Documento: "11444777000161", Nome: "Consumidor Teste", IndicadorIE: 9, Logradouro: "Rua de Teste", Numero: "1", Bairro: "Centro", Cidade: "Salvador", CodigoMunicipio: "2927408", UF: "BA", CEP: "40000000"},
		Transporte:   NotaTransporte{Modalidade: 9}, Itens: itens,
		Totais: NotaTotais{Produtos: num.S2(dd("100").Mul(qtd)), Desconto: num.S2(dd("10").Mul(qtd)), Total: num.S2(dd("90").Mul(qtd)), IBSCBS: totaisIBSCBS(itens)}}
}

func xmlSimplesTeste(t *testing.T, n NotaFiscal, cfg FiscalConfig) (string, []string) {
	t.Helper()
	motor, problemas := (&Service{}).paraNotaFiscal(t.Context(), n, cfg, 2, "12345678", n.Emissao)
	if len(problemas.lista) > 0 {
		return "", problemas.lista
	}
	raw, _, err := sefaz.GerarXML(motor)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), nil
}

func TestTribSNNoXMLDaLojaDoSimples(t *testing.T) {
	janeiro := time.Date(2027, 1, 5, 10, 0, 0, 0, brtTeste)
	// Venda (01 da loja), transferência (90 sugerido) e venda com a atividade trocada só no item (02).
	n := notaSimplesTeste(janeiro, itemSimplesTeste(1, "5102", "", "2027-01-05", true), itemSimplesTeste(2, "5152", "", "2027-01-05", true), itemSimplesTeste(3, "5102", "02", "2027-01-05", true))
	xml, probs := xmlSimplesTeste(t, n, cfgSimplesTeste(modoEmitir))
	if probs != nil {
		t.Fatal(probs)
	}
	item := `<IBSCBS><CST>000</CST><cClassTrib>000001</cClassTrib><gTribSN><gIBSSN><pIBSSN>0.50</pIBSSN><vIBSSN>0.45</vIBSSN></gIBSSN><gCBSSN><pCBSSN>1.2345</pCBSSN><vCBSSN>1.11</vCBSSN></gCBSSN></gTribSN></IBSCBS>`
	if strings.Count(xml, item) != 3 {
		t.Fatalf("cada item devia levar o gTribSN dourado:\n%s", xml)
	}
	if !strings.Contains(xml, `<IBSCBSTot><vBCIBSCBS>0.00</vBCIBSCBS><gTribSN><vIBSSN>1.35</vIBSSN><vCBSSN>3.33</vCBSSN></gTribSN></IBSCBSTot>`) {
		t.Fatalf("total do gTribSN:\n%s", xml)
	}
	if strings.Contains(xml, "gIBSCBS") || strings.Contains(xml, "tpRegimeIBSCBS") {
		t.Fatalf("CRT 1 sem regime regular não leva gIBSCBS nem tpRegimeIBSCBS:\n%s", xml)
	}
	atividades := []string{}
	for _, p := range strings.Split(xml, "<cAtivSN>")[1:] {
		atividades = append(atividades, p[:2])
	}
	if strings.Join(atividades, ",") != "01,90,02" {
		t.Fatalf("cAtivSN por item: %v", atividades)
	}
}

func TestTribSNViradaDoAno(t *testing.T) {
	itens := func(fato string) []NotaItem {
		return []NotaItem{itemSimplesTeste(1, "5102", "", fato, true), itemSimplesTeste(2, "5152", "", fato, true)}
	}
	// 31/12/2026, 23h59 em Salvador: nada de IBS/CBS e nada de 90 sugerido; o cAtivSN sai como em 2026 (o da loja).
	dezembro := time.Date(2026, 12, 31, 23, 59, 0, 0, brtTeste)
	xml, probs := xmlSimplesTeste(t, notaSimplesTeste(dezembro, itens("2026-12-31")...), cfgSimplesTeste(modoEmitir))
	if probs != nil {
		t.Fatal(probs)
	}
	if strings.Contains(xml, "IBSCBS") || strings.Count(xml, "<cAtivSN>01</cAtivSN>") != 2 {
		t.Fatalf("antes de 2027 a nota sai como sempre:\n%s", xml)
	}
	// 01/01/2027, 00h00: gTribSN e o 90 sugerido na transferência.
	janeiro := time.Date(2027, 1, 1, 0, 0, 0, 0, brtTeste)
	xml, probs = xmlSimplesTeste(t, notaSimplesTeste(janeiro, itens("2027-01-01")...), cfgSimplesTeste(modoEmitir))
	if probs != nil {
		t.Fatal(probs)
	}
	if strings.Count(xml, "<gTribSN>") != 3 || !strings.Contains(xml, "<cAtivSN>90</cAtivSN>") {
		t.Fatalf("a partir de 2027 o gTribSN sai em cada item e no total:\n%s", xml)
	}
	// Rascunho calculado em 2026 e emitido em 2027: pede para recalcular (nunca omite o grupo em silêncio).
	_, probs = xmlSimplesTeste(t, notaSimplesTeste(janeiro, itemSimplesTeste(1, "5102", "", "", false)), cfgSimplesTeste(modoEmitir))
	if !strings.Contains(strings.Join(probs, " "), "recalcule o rascunho") {
		t.Fatalf("rascunho de 2026 devia pedir recálculo: %v", probs)
	}
}

func TestTribSNDesligadoNaoMudaONota(t *testing.T) {
	janeiro := time.Date(2027, 1, 5, 10, 0, 0, 0, brtTeste)
	// Informativo (padrão): sem IBS/CBS no XML; o cAtivSN segue a atividade (com o 90 sugerido na transferência).
	xml, probs := xmlSimplesTeste(t, notaSimplesTeste(janeiro, itemSimplesTeste(1, "5102", "", "2027-01-05", false), itemSimplesTeste(2, "5152", "", "2027-01-05", false)), cfgSimplesTeste(modoInformativo))
	if probs != nil {
		t.Fatal(probs)
	}
	if strings.Contains(xml, "IBSCBS") || !strings.Contains(xml, "<cAtivSN>01</cAtivSN>") || !strings.Contains(xml, "<cAtivSN>90</cAtivSN>") {
		t.Fatalf("informativo:\n%s", xml)
	}
	// Loja sem atividade gravada: nenhum cAtivSN, nem o 90 sugerido (decisão da X-30), salvo a escolha feita no item.
	cfg := cfgSimplesTeste(modoInformativo)
	cfg.AtividadeSN = ""
	xml, probs = xmlSimplesTeste(t, notaSimplesTeste(janeiro, itemSimplesTeste(1, "5102", "", "2027-01-05", false), itemSimplesTeste(2, "5152", "", "2027-01-05", false), itemSimplesTeste(3, "5152", "90", "2027-01-05", false)), cfg)
	if probs != nil {
		t.Fatal(probs)
	}
	if strings.Count(xml, "<cAtivSN>") != 1 || !strings.Contains(xml, "<cAtivSN>90</cAtivSN>") {
		t.Fatalf("sem atividade gravada só o item escolhido leva cAtivSN:\n%s", xml)
	}
}

func TestAtividadeSNItem(t *testing.T) {
	cfg := cfgSimplesTeste(modoInformativo)
	jan, dez, nov := time.Date(2027, 1, 1, 0, 0, 0, 0, brtTeste), time.Date(2026, 12, 31, 23, 59, 59, 0, brtTeste), time.Date(2026, 11, 27, 10, 0, 0, 0, brtTeste)
	for _, c := range []struct {
		nome                  string
		emissao               time.Time
		finalidade, tipo      int
		cfop, escolhida, quer string
		sugerida              bool
		cfgAjuste             func(*FiscalConfig)
	}{
		{"venda", jan, 1, 1, "5102", "", "01", false, nil},
		{"transferência", jan, 1, 1, "5152", "", "90", true, nil},
		{"bonificação", jan, 1, 1, "5910", "", "90", true, nil},
		{"devolução", jan, 4, 1, "5202", "", "90", true, nil},
		{"nota de entrada", jan, 1, 0, "1102", "", "90", true, nil},
		{"escolha do item vence", jan, 1, 1, "5152", "01", "01", false, nil},
		{"transferência em dezembro", dez, 1, 1, "5152", "", "01", false, nil},
		{"antes do esquema", nov, 1, 1, "5102", "02", "", false, nil},
		{"regime normal comum", jan, 1, 1, "5152", "90", "", false, func(c *FiscalConfig) { c.CRT = 3 }},
		{"loja com 90", jan, 1, 1, "5152", "", "90", false, func(c *FiscalConfig) { c.AtividadeSN = "90" }},
	} {
		cc := cfg
		if c.cfgAjuste != nil {
			c.cfgAjuste(&cc)
		}
		got, sug := atividadeSNItem(cc, c.emissao, c.finalidade, c.tipo, c.cfop, c.escolhida)
		if got != c.quer || sug != c.sugerida {
			t.Errorf("%s: %q (sugerida %v), esperado %q (%v)", c.nome, got, sug, c.quer, c.sugerida)
		}
	}
}

func TestEmitirSimplesConfig(t *testing.T) {
	for _, c := range []struct {
		crt                         int
		modo, pIBS, pCBS, atividade string
		erro                        bool
	}{
		{1, modoEmitir, "0.5", "1.2", "01", false}, {1, modoEmitir, "", "1.2", "01", true}, {1, modoInformativo, "", "", "", false},
		{2, modoEmitir, "0.5", "", "01", true}, {2, modoEmitir, "", "1.2", "01", false}, {3, modoEmitir, "", "", "", false}, {4, modoEmitir, "0.5", "1.2", "01", true},
		// Atividade do Simples obrigatória para emitir (o cAtivSN define o cálculo do gTribSN) e alíquotas com até 4 casas (TDec_0302_04RTC).
		{1, modoEmitir, "0.5", "1.2", "", true}, {1, modoInformativo, "0.5", "1.2", "", false},
		{1, modoEmitir, "0.5", "1.2345", "01", false}, {1, modoEmitir, "0.5", "1.23400", "01", false}, {1, modoEmitir, "1.23456", "1.2", "01", true},
	} {
		if got := len(conferirEmitirSimples(c.crt, c.modo, c.pIBS, c.pCBS, c.atividade)) > 0; got != c.erro {
			t.Errorf("CRT %d %s (%q, %q, atividade %q): erro=%v", c.crt, c.modo, c.pIBS, c.pCBS, c.atividade, got)
		}
	}
	if e := conferirEmitirSimples(1, modoEmitir, "1.23456", "1.2", "01"); e["ibscbs_sn_p_ibs"] != msgCasasAliquotaPGDAS {
		t.Errorf("5 casas: %v", e)
	}
	if e := conferirEmitirSimples(1, modoEmitir, "0.5", "1.2", ""); !strings.Contains(e["atividade_sn"], "atividade do Simples") {
		t.Errorf("sem atividade: %v", e)
	}
	if e := conferirRegimeIBSCBS(1, 1, modoEmitir); e["ibscbs_regime"] == "" {
		t.Error("regime regular com emitir devia ser recusado (gIBSCBS do Simples ainda não gerado)")
	}
	if e := conferirRegimeIBSCBS(3, 2, modoEmitir); !strings.Contains(e["ibscbs_regime"], "o Nitrous ainda não gera") {
		t.Errorf("opção pendente com emitir: %v", e)
	}
}

// Devolução da loja do Simples em «emitir» (2027): a NF-e do fornecedor do regime normal tem IBSCBS sem gTribSN. A devolução sai sem o
// grupo e sem bloqueio (NT 2026.005 §2.4), em vez de pedir para recalcular para sempre.
func TestTribSNDevolucaoSemGTribSNNaOrigem(t *testing.T) {
	janeiro := time.Date(2027, 1, 5, 10, 0, 0, 0, brtTeste)
	it := itemSimplesTeste(1, "5202", "", "", false)
	it.Impostos.IBSCBS = IBSCBSItem{Situacao: "000", Classificacao: "000001", Estado: string(ibscbs.Calculado), Emite: true, DataFatoGerador: "2026-11-05",
		Grupo: true, Base: "90.00", ValorCBS: "0.81", ValorIBSUF: "0.09", ValorIBSMun: "0.00", ValorIBS: "0.09",
		CBS: &IBSCBSTributoItem{Aliquota: "0.9", Valor: "0.81"}, IBSUF: &IBSCBSTributoItem{Aliquota: "0.1", Valor: "0.09"}, IBSMun: &IBSCBSTributoItem{Aliquota: "0", Valor: "0.00"}}
	if !espelharIBSCBSSimples(&it.Impostos.IBSCBS, janeiro, false) || it.Impostos.IBSCBS.Estado != "" {
		t.Fatalf("o grupo do regime normal devia ser descartado: %+v", it.Impostos.IBSCBS)
	}
	n := notaSimplesTeste(janeiro, it)
	n.Finalidade, n.TipoOperacao, n.NFeReferenciadas = 4, 1, []string{chaveTeste(t, "12345678", 10)}
	xml, probs := xmlSimplesTeste(t, n, cfgSimplesTeste(modoEmitir))
	if probs != nil {
		t.Fatalf("a devolução sem gTribSN na origem não pode ser bloqueada: %v", probs)
	}
	if strings.Contains(xml, "IBSCBS") || !strings.Contains(xml, "<cAtivSN>90</cAtivSN>") {
		t.Fatalf("devolução sem o grupo IBSCBS, com o 90 automático:\n%s", xml)
	}
	// Rascunho já espelhado (edição seguinte): nada a descartar, nenhum aviso repetido.
	if espelharIBSCBSSimples(&it.Impostos.IBSCBS, janeiro, false) {
		t.Fatal("o rascunho já sem grupo não devia avisar de novo")
	}
}

// Devolução que espelha o gTribSN da origem: mantém o cAtivSN da origem (os valores compõem a receita bruta), sem o 90 automático.
func TestTribSNDevolucaoMantemAtividadeDaOrigem(t *testing.T) {
	janeiro := time.Date(2027, 1, 5, 10, 0, 0, 0, brtTeste)
	cfg := cfgSimplesTeste(modoEmitir)
	it := itemSimplesTeste(1, "5202", "", "2027-01-02", true)
	it.Impostos.IBSCBS.Simples.Atividade = "02"
	if espelharIBSCBSSimples(&it.Impostos.IBSCBS, janeiro, false) || !it.Impostos.IBSCBS.Emite || it.Impostos.IBSCBS.DataFatoGerador != "2027-01-05" {
		t.Fatalf("o gTribSN da origem devia seguir na devolução: %+v", it.Impostos.IBSCBS)
	}
	if a := atividadeDaOrigem(&it.Impostos, cfg); a != "02" {
		t.Fatalf("atividade da origem: %q", a)
	}
	it.Impostos.IBSCBS.Simples.Atividade = ""
	if a := atividadeDaOrigem(&it.Impostos, cfg); a != "01" {
		t.Fatalf("sem o código da origem vale a atividade da loja: %q", a)
	}
	if a := atividadeDaOrigem(&ImpostosItem{}, cfg); a != "" {
		t.Fatalf("sem gTribSN na origem a regra automática decide: %q", a)
	}
	it.AtividadeSN = "02"
	n := notaSimplesTeste(janeiro, it)
	n.Finalidade, n.NFeReferenciadas = 4, []string{chaveTeste(t, "12345678", 11)}
	id := uuid.New()
	n.DevolucaoVendaID = &id
	// A devolução vinculada mantém as alíquotas da origem, mesmo que a configuração tenha mudado.
	cfg.IBSCBSSNPIBS = "0.6"
	xml, probs := xmlSimplesTeste(t, n, cfg)
	if probs != nil {
		t.Fatal(probs)
	}
	if !strings.Contains(xml, "<cAtivSN>02</cAtivSN>") || !strings.Contains(xml, "<vIBSSN>0.45</vIBSSN>") {
		t.Fatalf("devolução espelhada:\n%s", xml)
	}
}

// Rascunho calculado com alíquotas do PGDAS que mudaram depois: bloqueia a emissão (não só a troca de ano).
func TestTribSNAliquotaDoRascunhoDesatualizada(t *testing.T) {
	janeiro := time.Date(2027, 1, 5, 10, 0, 0, 0, brtTeste)
	cfg := cfgSimplesTeste(modoEmitir)
	cfg.IBSCBSSNPCBS = "1.3"
	_, probs := xmlSimplesTeste(t, notaSimplesTeste(janeiro, itemSimplesTeste(1, "5102", "", "2027-01-05", true)), cfg)
	if !strings.Contains(strings.Join(probs, " "), "diferem das registradas na configuração fiscal: recalcule o rascunho e confira a data de emissão") {
		t.Fatalf("alíquota desatualizada devia bloquear: %v", probs)
	}
	// A mesma alíquota com zeros à direita é a mesma alíquota.
	cfg.IBSCBSSNPCBS, cfg.IBSCBSSNPIBS = "1.23450", "0.50"
	if _, probs = xmlSimplesTeste(t, notaSimplesTeste(janeiro, itemSimplesTeste(1, "5102", "", "2027-01-05", true)), cfg); probs != nil {
		t.Fatal(probs)
	}
}

// Virada do ano em loja com fuso de UTC−4 (Amazonas): 00h30 de Brasília em 01/01/2027 ainda é 31/12 no fuso da loja. O rascunho calculado
// para 2027 (data do fato gerador em Brasília) não pode ser bloqueado até a meia-noite local.
func TestTribSNViradaDoAnoEmOutroFuso(t *testing.T) {
	manaus := time.FixedZone("AMT", -4*3600)
	emissao := time.Date(2026, 12, 31, 23, 30, 0, 0, manaus) // 01/01/2027 00h30 em Brasília
	cfg := cfgSimplesTeste(modoEmitir)
	cfg.UF = "AM"
	xml, probs := xmlSimplesTeste(t, notaSimplesTeste(emissao, itemSimplesTeste(1, "5102", "", "2027-01-01", true)), cfg)
	if probs != nil {
		t.Fatalf("a loja de UTC−4 não pode ficar bloqueada entre 00h de Brasília e a meia-noite local: %v", probs)
	}
	if !strings.Contains(xml, "<gTribSN>") {
		t.Fatalf("o gTribSN vale desde 00h de Brasília:\n%s", xml)
	}
}

// itemSublimiteTeste é o item de R$ 100,00 (base 90,00) da loja no excesso de sublimite (CRT 2) em 2027: gIBSCBS do regime regular com
// a CBS zerada e, no Simples, só a CBS (NT 2026.005 §2.3).
func itemSublimiteTeste(ordem int, fato string) NotaItem {
	it := itemSimplesTeste(ordem, "5102", "01", fato, true)
	it.Impostos = CalcularItem(entrada(2, regra("40", "49"))) // o CRT 2 usa CST no ICMS, como o regime normal
	it.Impostos.IBSCBS = IBSCBSItem{Situacao: "000", Classificacao: "000001", Estado: string(ibscbs.Calculado), Emite: true, DataFatoGerador: fato,
		Grupo: true, Base: "90.00", ValorCBS: "0.00", ValorIBSUF: "0.05", ValorIBSMun: "0.05", ValorIBS: "0.10",
		CBS: &IBSCBSTributoItem{Aliquota: "0", Valor: "0.00"}, IBSUF: &IBSCBSTributoItem{Aliquota: "0.05", Valor: "0.05"}, IBSMun: &IBSCBSTributoItem{Aliquota: "0.05", Valor: "0.05"},
		Simples: &IBSCBSSimplesItem{ReceitaBruta: "90.00", TipoReceita: 1, Base: "90.00", AliquotaCBS: "1.2345", ValorIBS: "0.00", ValorCBS: "1.11", Total: "1.11"}}
	return it
}

func cfgSublimiteTeste(modo string) FiscalConfig {
	cfg := cfgSimplesTeste(modo)
	cfg.CRT, cfg.IBSCBSSNPIBS = 2, ""
	return cfg
}

func TestSublimiteNoXML(t *testing.T) {
	janeiro := time.Date(2027, 1, 5, 10, 0, 0, 0, brtTeste)
	xml, probs := xmlSimplesTeste(t, notaSimplesTeste(janeiro, itemSublimiteTeste(1, "2027-01-05")), cfgSublimiteTeste(modoEmitir))
	if probs != nil {
		t.Fatal(probs)
	}
	for _, quer := range []string{"<gIBSCBS>", "<vIBS>0.10</vIBS>", "<gCBSSN><pCBSSN>1.2345</pCBSSN><vCBSSN>1.11</vCBSSN></gCBSSN>",
		"<gTribSN><vIBSSN>0.00</vIBSSN><vCBSSN>1.11</vCBSSN></gTribSN>", "<vBCIBSCBS>90.00</vBCIBSCBS>"} {
		if !strings.Contains(xml, quer) {
			t.Fatalf("faltou %s:\n%s", quer, xml)
		}
	}
	if strings.Contains(xml, "<gIBSSN>") {
		t.Fatalf("no sublimite o IBS não é do Simples:\n%s", xml)
	}
	// Sem o gIBSCBS calculado não sai nota: o IBS do regime regular não pode ser omitido.
	sem := itemSublimiteTeste(1, "2027-01-05")
	sem.Impostos.IBSCBS.Estado = "simples"
	if _, probs = xmlSimplesTeste(t, notaSimplesTeste(janeiro, sem), cfgSublimiteTeste(modoEmitir)); !strings.Contains(strings.Join(probs, " "), "recalcule o rascunho") {
		t.Fatalf("era para recusar: %v", probs)
	}
	// Informativo (e tudo de 2026): sem IBS/CBS no XML.
	xml, probs = xmlSimplesTeste(t, notaSimplesTeste(janeiro, itemSublimiteTeste(1, "2027-01-05")), cfgSublimiteTeste(modoInformativo))
	if probs != nil || strings.Contains(xml, "IBSCBS") {
		t.Fatalf("informativo: %v\n%s", probs, xml)
	}
}

// A loja no sublimite informa o gIBSCBS: a devolução de uma nota sem gTribSN (fornecedor do regime normal) espelha o grupo dela, com os
// totais do IBS/CBS e sem gTribSN (NT 2026.005 §2.4).
func TestSublimiteDevolucaoSemGTribSNNaOrigem(t *testing.T) {
	janeiro := time.Date(2027, 1, 5, 10, 0, 0, 0, brtTeste)
	it := itemSublimiteTeste(1, "2027-01-02")
	it.CFOP, it.Impostos.IBSCBS.Simples = "5202", nil
	if espelharIBSCBSSimples(&it.Impostos.IBSCBS, janeiro, true) || !it.Impostos.IBSCBS.Emite {
		t.Fatalf("o grupo da origem devia seguir na devolução: %+v", it.Impostos.IBSCBS)
	}
	n := notaSimplesTeste(janeiro, it)
	n.Finalidade, n.NFeReferenciadas = 4, []string{chaveTeste(t, "12345678", 12)}
	id := uuid.New()
	n.DevolucaoVendaID = &id
	xml, probs := xmlSimplesTeste(t, n, cfgSublimiteTeste(modoEmitir))
	if probs != nil {
		t.Fatal(probs)
	}
	if !strings.Contains(xml, "<gIBSCBS>") || !strings.Contains(xml, "<vIBS>0.10</vIBS>") || strings.Contains(xml, "gTribSN") {
		t.Fatalf("devolução espelhada:\n%s", xml)
	}
}
