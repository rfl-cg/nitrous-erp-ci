package sped

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func d55(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// entradaDifalST: loja da BA com uma venda a consumidor final de SP (DIFAL e FCP), uma venda com ST para um revendedor de PE e uma
// compra com ST retida pelo fornecedor de SP (sem direito a crédito).
func entradaDifalST(ini time.Time) Entrada {
	fim := ini.AddDate(0, 1, -1)
	chave := func(n string) string { return strings.Repeat(n, 44) }
	venda := ItemDoc{Num: 1, CodItem: "A1", Descr: "Arroz", Unid: "UN", Qtd: d55("1"), VlItem: d55("100"), CST: "000", CFOP: "6108", BC: d55("100"), Aliq: d55("12"), Vl: d55("12"),
		VlICMSUFDest: d55("6"), VlFCPUFDest: d55("2")}
	comST := ItemDoc{Num: 1, CodItem: "A1", Descr: "Arroz", Unid: "UN", Qtd: d55("1"), VlItem: d55("100"), CST: "010", CFOP: "6403", BC: d55("100"), Aliq: d55("12"), Vl: d55("12"),
		BCST: d55("140"), AliqST: d55("18"), VlST: d55("13.20")}
	compra := ItemDoc{Num: 1, CodItem: "A1", Descr: "Arroz", Unid: "UN", Qtd: d55("1"), VlItem: d55("100"), CST: "010", CFOP: "2403", BCST: d55("140"), AliqST: d55("18"), VlST: d55("9")}
	doc := func(oper, emit, part, uf, num, total string, it ItemDoc) Documento {
		d := Documento{Oper: oper, Emit: emit, CodPart: part, Mod: "55", Sit: "00", Ser: "1", Num: num, Chave: chave(num[:1]), DtDoc: ini, DtES: ini,
			VlDoc: d55(total), VlMerc: it.VlItem, IndFrt: "9", BCST: it.BCST, ST: it.VlST, Itens: []ItemDoc{it}}
		if emit == "0" {
			d.UFNota = uf
		}
		return d
	}
	part := func(cod, mun string) Participante {
		return Participante{Cod: cod, Nome: "P " + cod, CNPJ: cod, IE: "1", CodMun: mun}
	}
	return Entrada{Ini: ini, Fim: fim,
		Estab:         Estabelecimento{Nome: "Loja Teste", CNPJ: "11222333000181", UF: "BA", IE: "123456", CodMun: "2927408", CRT: 3},
		Contador:      Contador{Nome: "Contador", CPF: "11144477735", CRC: "BA-1"},
		Participantes: []Participante{part("11111111000191", "3550308"), part("22222222000191", "2611606"), part("33333333000191", "3550308")},
		Produtos:      []Produto{{Cod: "A1", Descr: "Arroz", Unid: "UN", NCM: "10063021"}},
		Docs: []Documento{
			doc("1", "0", "11111111000191", "SP", "10", "100", venda),
			doc("1", "0", "22222222000191", "PE", "20", "113.20", comST),
			doc("0", "1", "33333333000191", "", "30", "109", compra),
		},
	}
}

func guias() *DifalST {
	venc := time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)
	g := func(c string) Guia { return Guia{CodReceita: c, Vencimento: venc} }
	return &DifalST{UFs: []ParamsUF{
		{UF: "PE", IEST: "987654", ST: g("ST-PE")},
		{UF: "SP", DIFAL: g("DIF-SP"), FCP: g("FCP-SP")},
	}}
}

func registros(r Resultado, reg string) (out []string) {
	for _, l := range r.Linhas {
		if l[0] == reg {
			out = append(out, "|"+strings.Join(l, "|")+"|")
		}
	}
	return out
}

func confere(t *testing.T, r Resultado, reg string, quer ...string) {
	t.Helper()
	if got := registros(r, reg); fmt.Sprint(got) != fmt.Sprint(quer) {
		t.Errorf("%s:\nquer %q\nveio %q", reg, quer, got)
	}
}

func TestDifalSTGeraE200E300(t *testing.T) {
	in := entradaDifalST(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	in.DifalST = guias()
	r := Gerar(in)
	confere(t, r, "0015", "|0015|PE|987654|")
	confere(t, r, "C101", "|C101|2,00|6,00|0,00|")
	confere(t, r, "E200", "|E200|PE|01102026|31102026|")
	confere(t, r, "E210", "|E210|1|0,00|0,00|0,00|0,00|0,00|13,20|0,00|0,00|13,20|0,00|13,20|0,00|0,00|")
	confere(t, r, "E250", "|E250|999|13,20|09112026|ST-PE|||||102026|")
	// o registro 0015 obriga também o E300 da UF, mesmo sem DIFAL
	confere(t, r, "E300", "|E300|PE|01102026|31102026|", "|E300|SP|01102026|31102026|")
	confere(t, r, "E310",
		"|E310|0|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|",
		"|E310|1|0,00|6,00|0,00|0,00|0,00|6,00|0,00|6,00|0,00|0,00|0,00|2,00|0,00|0,00|0,00|2,00|0,00|2,00|0,00|0,00|")
	confere(t, r, "E316", "|E316|000|6,00|09112026|DIF-SP|||||102026|", "|E316|006|2,00|09112026|FCP-SP|||||102026|")
	// a compra com ST perde o imposto na entrada, mas o valor da operação continua com ele (100 + 9)
	confere(t, r, "C190",
		"|C190|000|6108|12,00|100,00|100,00|12,00|0,00|0,00|0,00|0,00||",
		"|C190|010|6403|12,00|113,20|100,00|12,00|140,00|13,20|0,00|0,00||",
		"|C190|010|2403|0,00|109,00|0,00|0,00|0,00|0,00|0,00|0,00||")
	if p := Validar(in); Bloqueantes(p) != 0 {
		t.Fatalf("sem bloqueio esperado: %+v", p)
	}
	if !strings.Contains(fmt.Sprint(Validar(in)), "st_sem_credito") {
		t.Errorf("faltou o aviso da ST sem crédito: %+v", Validar(in))
	}
	if p := PendenciasDasGuias(r.UFs); len(p) != 0 {
		t.Errorf("guias completas: %+v", p)
	}
	// bloco E contado: E990 confere
	for _, l := range r.Linhas {
		if l[0] == "E990" && l[1] != fmt.Sprint(linhasDoBlocoE(r)) {
			t.Errorf("E990 %s x %d", l[1], linhasDoBlocoE(r))
		}
	}
}

func linhasDoBlocoE(r Resultado) (n int) {
	for _, l := range r.Linhas {
		if l[0][0] == 'E' {
			n++
		}
	}
	return n
}

// Desligada, o arquivo é o mesmo, mesmo com DIFAL e ST nas notas: nem C101, nem E200, nem a ST da compra sai do C190.
func TestDifalSTDesligadaNaoMudaOArquivo(t *testing.T) {
	in := entradaDifalST(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	com := Gerar(in)
	sem := entradaDifalST(in.Ini)
	for i := range sem.Docs {
		sem.Docs[i].UFNota = ""
		for j := range sem.Docs[i].Itens {
			sem.Docs[i].Itens[j].VlICMSUFDest = decimal.Zero
		}
	}
	if string(Gerar(sem).Conteudo) != string(com.Conteudo) {
		t.Fatal("com a chave desligada os campos novos não podem mudar o arquivo")
	}
	for _, reg := range []string{"0015", "C101", "E200", "E300"} {
		if len(registros(com, reg)) != 0 {
			t.Errorf("%s não sai com a chave desligada", reg)
		}
	}
	if !strings.Contains(fmt.Sprint(Validar(in)), "doc_st ") {
		t.Errorf("desligada, a saída com ST continua bloqueando: %+v", Validar(in))
	}
}

// Desligada, um mês com ST e FCP do destino sai byte a byte como saía na origin/main (o dourado foi gerado por aquele código),
// mesmo com os campos novos do SPED-55 preenchidos.
func TestDifalSTDesligadaIgualAMain(t *testing.T) {
	in := entradaDouradaDesligada()
	for i := range in.Docs {
		in.Docs[i].UFNota = "SP"
		for j := range in.Docs[i].Itens {
			in.Docs[i].Itens[j].VlICMSUFDest = d55("6")
		}
	}
	confereGolden(t, "efd_difal_st_desligada.golden.txt", string(Gerar(in).Conteudo))
	// o mês tem o que a chave muda: ligada, o arquivo é outro
	antes := string(Gerar(in).Conteudo)
	in.DifalST = &DifalST{}
	for _, reg := range []string{"C101", "E200", "E300"} {
		if len(registros(Gerar(in), reg)) == 0 {
			t.Errorf("ligada devia trazer %s", reg)
		}
	}
	if string(Gerar(in).Conteudo) == antes {
		t.Fatal("ligada não mudou o arquivo")
	}
}

// Devolução por entrada própria: no C101 o valor da UF do cliente vai em VL_ICMS_UF_REM (Guia, C101) e é ele que o E310 credita.
func TestDifalSTDevolucaoComDIFAL(t *testing.T) {
	in := entradaDifalST(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	volta := in.Docs[0]
	volta.Oper, volta.Num, volta.Chave = "0", "40", strings.Repeat("4", 44)
	volta.Itens = slices.Clone(volta.Itens)
	volta.Itens[0].CFOP = "2202"
	in.Docs = append(in.Docs, volta)
	in.DifalST = guias()
	r := Gerar(in)
	confere(t, r, "C101", "|C101|2,00|6,00|0,00|", "|C101|2,00|0,00|6,00|")
	if got := registros(r, "E310")[1]; got != "|E310|1|0,00|6,00|0,00|6,00|0,00|0,00|0,00|0,00|0,00|0,00|0,00|2,00|0,00|2,00|0,00|0,00|0,00|0,00|0,00|0,00|" {
		t.Errorf("E310 SP: débito e crédito se anulam: %s", got)
	}
	if len(registros(r, "E316")) != 0 {
		t.Errorf("sem valor a recolher não há E316: %v", registros(r, "E316"))
	}
	aviso := fmt.Sprint(Validar(in))
	for _, quer := range []string{"difal_devolucao", "entra", "como crédito", "estorne", "SP31"} {
		if !strings.Contains(aviso, quer) && !(quer == "entra" && strings.Contains(aviso, "entram")) {
			t.Errorf("aviso sem %q: %s", quer, aviso)
		}
	}
	// sem DIFAL na nota (a devolução automática), o aviso diz que nada foi creditado
	in.Docs[3].Itens[0].VlICMSUFDest, in.Docs[3].Itens[0].VlFCPUFDest = decimal.Zero, decimal.Zero
	r = Gerar(in)
	confere(t, r, "C101", "|C101|2,00|6,00|0,00|")
	if aviso := fmt.Sprint(Validar(in)); !strings.Contains(aviso, "sem DIFAL na nota") || !strings.Contains(aviso, "não é lançado") {
		t.Errorf("devolução sem DIFAL: %s", aviso)
	}
}

// Mês sem DIFAL nem ST: ligar a chave não muda um byte.
func TestDifalSTMesSemMovimentoFicaIgual(t *testing.T) {
	base := entradaDifalST(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	base.Docs = base.Docs[:1]
	base.Docs[0].Itens[0].VlICMSUFDest, base.Docs[0].Itens[0].VlFCPUFDest = decimal.Zero, decimal.Zero
	antes := Gerar(base)
	base.DifalST = &DifalST{}
	depois := Gerar(base)
	if string(antes.Conteudo) != string(depois.Conteudo) || len(depois.UFs) != 0 {
		t.Fatalf("mês sem DIFAL/ST mudou:\n%s", depois.Conteudo)
	}
}

func TestDifalSTSaldosAjustesELeiaute021(t *testing.T) {
	in := entradaDifalST(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	st := guias()
	st.UFs[1].SaldoDIFAL = d55("10") // maior que o débito: sobra 4,00 a transportar e não há guia do DIFAL
	st.UFs[0].SaldoST = d55("3.20")
	st.Ajustes = []AjusteUF{
		{Codigo: "PE149999", Descricao: "Dedução", Valor: d55("1"), Docs: []AjusteDoc{{CodPart: "22222222000191", Mod: "55", Ser: "1", Num: "20", Chave: strings.Repeat("2", 44), CodItem: "A1", DtDoc: in.Ini, Valor: d55("1")}}},
		{Codigo: "PE159999", Descricao: "Débito especial", Valor: d55("0.50")},
		{Codigo: "SP309999", Descricao: "Outro débito FCP", Valor: d55("1"), Docs: []AjusteDoc{{Mod: "55", Ser: "1", Num: "10", Chave: strings.Repeat("1", 44), DtDoc: in.Ini, Valor: d55("1")}}},
	}
	in.DifalST = st
	r := Gerar(in)
	confere(t, r, "E210", "|E210|1|3,20|0,00|0,00|0,00|0,00|13,20|0,00|0,00|10,00|1,00|9,00|0,00|0,50|")
	confere(t, r, "E220",
		"|E220|PE149999|Dedução|1,00|0|",
		"|E220|PE159999|Débito especial|0,50|0|")
	confere(t, r, "E240", "|E240|22222222000191|55|1||20|01012027|A1|1,00|"+strings.Repeat("2", 44)+"|")
	confere(t, r, "E250", "|E250|999|9,50|09112026|ST-PE|||||012027|")
	confere(t, r, "E311", "|E311|SP309999|Outro débito FCP|1,00|")
	confere(t, r, "E313", "|E313||55|1||10|"+strings.Repeat("1", 44)+"|01012027||1,00|")
	if got := registros(r, "E310")[1]; got != "|E310|1|10,00|6,00|0,00|0,00|0,00|0,00|0,00|0,00|4,00|0,00|0,00|2,00|1,00|0,00|0,00|3,00|0,00|3,00|0,00|0,00|" {
		t.Errorf("E310 SP: %s", got)
	}
	confere(t, r, "E316", "|E316|006|3,00|09112026|FCP-SP|||||012027|")
}

func TestDifalSTGuiasEBloqueios(t *testing.T) {
	in := entradaDifalST(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	in.DifalST = &DifalST{}
	r := Gerar(in)
	var cods []string
	for _, p := range PendenciasDasGuias(r.UFs) {
		cods = append(cods, p.Codigo+" "+p.Referencia)
	}
	if fmt.Sprint(cods) != "[e250 PE e316_difal SP e316_fcp SP]" {
		t.Errorf("guias que faltam: %v", cods)
	}
	// devolução de compra com ST destacada depende da UF: continua bloqueando
	dev := entradaDifalST(in.Ini)
	dev.DifalST = &DifalST{}
	dev.Docs[1].Itens[0].CFOP = "6411"
	if s := fmt.Sprint(Validar(dev)); !strings.Contains(s, "doc_st_devolucao") {
		t.Errorf("devolução com ST: %s", s)
	}
	// a devolução de compra de combustível não está na tabela do relatório por CFOP e também bloqueia
	dev.Docs[1].Itens[0].CFOP = "6661"
	if s := fmt.Sprint(Validar(dev)); !strings.Contains(s, "doc_st_devolucao") {
		t.Errorf("devolução de combustível com ST: %s", s)
	}
	// ligada, a entrada com ST continua pedindo a conferência do CFOP
	ligada := entradaDifalST(in.Ini)
	ligada.DifalST = &DifalST{}
	if s := fmt.Sprint(Validar(ligada)); !strings.Contains(s, "doc_st_entrada") || !strings.Contains(s, "CFOP 2403") {
		t.Errorf("aviso do CFOP da entrada: %s", s)
	}
	// retorno com ST destacada que não é devolução de compra: não bloqueia, mas avisa
	for _, cfop := range []string{"5503", "6503", "5555", "6555", "5918", "6918", "5919", "6919"} {
		ret := entradaDifalST(in.Ini)
		ret.DifalST = &DifalST{}
		ret.Docs[1].Itens[0].CFOP = cfop
		if s := fmt.Sprint(Validar(ret)); !strings.Contains(s, "st_retorno") || strings.Contains(s, "doc_st_devolucao") {
			t.Errorf("retorno %s com ST: %s", cfop, s)
		}
	}
	if s := fmt.Sprint(Validar(ligada)); strings.Contains(s, "st_retorno") {
		t.Errorf("venda com ST não é retorno: %s", s)
	}
	// o mesmo participante com endereço de outra UF na nota
	outra := entradaDifalST(in.Ini)
	outra.DifalST = &DifalST{}
	outra.Docs[0].UFNota = "RJ"
	if s := fmt.Sprint(Validar(outra)); !strings.Contains(s, "doc_uf_participante") {
		t.Errorf("UF divergente: %s", s)
	}
}

func TestLerCodigoAjuste(t *testing.T) {
	for cod, ok := range map[string]bool{"SP109999": true, "SP259999": true, "BA350001": true, "SP009999": false, "XX109999": false, "SP169999": false, "SP10999": false, "SP1099AB": false} {
		if _, _, _, got := LerCodigoAjuste(cod); got != ok {
			t.Errorf("%s: %v", cod, got)
		}
	}
}
