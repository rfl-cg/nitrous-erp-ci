package sped

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// Número de campos (contando o REG) de cada registro, conforme o Guia Prático da EFD-Contribuições 1.34.
var camposContrib = map[string]int{
	"0000": 14, "0001": 2, "0100": 14, "0110": 5, "0140": 9, "0150": 13, "0190": 3, "0200": 12, "0500": 9, "0990": 2,
	"A001": 2, "A010": 2, "A100": 21, "A170": 18, "A990": 2,
	"C001": 2, "C010": 3, "C100": 29, "C170": 37, "C175": 18, "C990": 2,
	"D001": 2, "D990": 2, "F001": 2, "F010": 2, "F100": 19, "F990": 2, "I001": 2, "I990": 2,
	"M001": 2, "M100": 15, "M105": 10, "M200": 13, "M205": 4, "M210": 16, "M400": 5, "M410": 5,
	"M500": 15, "M505": 10, "M600": 13, "M605": 4, "M610": 16, "M800": 5, "M810": 5, "M990": 2,
	"P001": 2, "P990": 2, "1001": 2, "1100": 18, "1500": 18, "1990": 2, "9001": 2, "9900": 3, "9990": 2, "9999": 2,
}

func entradaContrib() EntradaContrib {
	ini := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	fim := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	cnpj := "11222333000181"
	venda := ContribItem{Num: 1, CodItem: "A1", Descr: "Arroz", Unid: "UN", Qtd: d("2"), VlItem: d("1000"), CSTICMS: "000", CFOP: "5102", BCICMS: d("1000"), AliqICMS: d("18"), VlICMS: d("180"),
		CSTPIS: "01", BCPIS: d("820"), AliqPIS: d("1.65"), VlPIS: d("13.53"), CSTCofins: "01", BCCofins: d("820"), AliqCof: d("7.6"), VlCofins: d("62.32")}
	compra := ContribItem{Num: 1, CodItem: "A1", Descr: "Arroz", Unid: "UN", Qtd: d("5"), VlItem: d("400"), CSTICMS: "000", CFOP: "1102",
		CSTPIS: "50", BCPIS: d("400"), AliqPIS: d("1.65"), VlPIS: d("6.60"), CSTCofins: "50", BCCofins: d("400"), AliqCof: d("7.6"), VlCofins: d("30.40")}
	monofasico := ContribItem{Num: 1, CodItem: "A2", Descr: "Pneu", Unid: "UN", Qtd: d("1"), VlItem: d("300"), CSTICMS: "000", CFOP: "5102", CSTPIS: "04", CSTCofins: "04"}
	nfce := ContribItem{Num: 1, CodItem: "A1", Descr: "Arroz", Unid: "UN", Qtd: d("1"), VlItem: d("100"), CFOP: "5102",
		CSTPIS: "01", BCPIS: d("100"), AliqPIS: d("1.65"), VlPIS: d("1.65"), CSTCofins: "01", BCCofins: d("100"), AliqCof: d("7.6"), VlCofins: d("7.60")}
	srv := ContribItem{Num: 1, CodItem: "SRV", Descr: "Serviço", VlItem: d("2000"), CSTPIS: "01", BCPIS: d("2000"), AliqPIS: d("1.65"), VlPIS: d("33.00"), CSTCofins: "01", BCCofins: d("2000"), AliqCof: d("7.6"), VlCofins: d("152.00")}
	return EntradaContrib{Ini: ini, Fim: fim,
		Matriz:   Estabelecimento{Nome: "Matriz Ltda", CNPJ: cnpj, UF: "BA", CodMun: "2927408"},
		Contador: Contador{Nome: "Contador Teste", CPF: "11144477735", CRC: "BA-000123"},
		Estabs:   []ContribEstab{{CNPJ: cnpj, Nome: "Matriz Ltda", UF: "BA", IE: "123", CodMun: "2927408"}},
		Participantes: []Participante{{Cod: "99999999000191", Nome: "Cliente", CNPJ: "99999999000191", CodMun: "2927408"},
			{Cod: "44555666000100", Nome: "Fornecedor", CNPJ: "44555666000100", CodMun: "2927408"}},
		Produtos: []Produto{{Cod: "A1", Descr: "Arroz", Unid: "UN", NCM: "10063021"}, {Cod: "A2", Descr: "Pneu", Unid: "UN", NCM: "40111000"}, {Cod: "SRV", Descr: "Serviço", Unid: "UN", Tipo: "09"}},
		Docs: []ContribDoc{
			{CNPJ: cnpj, Oper: "1", Emit: "0", CodPart: "99999999000191", Mod: "55", Sit: "00", Ser: "1", Num: "10", Chave: strings.Repeat("1", 44), DtDoc: ini, VlDoc: d("1000"), VlMerc: d("1000"), IndFrt: "9", Itens: []ContribItem{venda}},
			{CNPJ: cnpj, Oper: "1", Emit: "0", CodPart: "99999999000191", Mod: "55", Sit: "00", Ser: "1", Num: "12", Chave: strings.Repeat("3", 44), DtDoc: ini, VlDoc: d("300"), VlMerc: d("300"), IndFrt: "9", Itens: []ContribItem{monofasico}},
			{CNPJ: cnpj, Oper: "1", Emit: "0", Mod: "55", Sit: "02", Ser: "1", Num: "11", Chave: strings.Repeat("1", 44)},
			{CNPJ: cnpj, Oper: "1", Emit: "0", Mod: "65", Sit: "00", Ser: "1", Num: "5", Chave: strings.Repeat("4", 44), DtDoc: ini, VlDoc: d("100"), VlMerc: d("100"), IndFrt: "9", Itens: []ContribItem{nfce}},
			{CNPJ: cnpj, Oper: "0", Emit: "1", CodPart: "44555666000100", Mod: "55", Sit: "00", Ser: "1", Num: "20", Chave: strings.Repeat("2", 44), DtDoc: ini, VlDoc: d("400"), VlMerc: d("400"), IndFrt: "9", Itens: []ContribItem{compra}},
		},
		Servicos: []ContribServico{{CNPJ: cnpj, CodPart: "99999999000191", Sit: "00", Ser: "1", Num: "7", Chave: "ABC123", DtDoc: ini, VlDoc: d("2000"), BCPIS: d("2000"), PIS: d("33"), BCCofins: d("2000"), Cofins: d("152"), Item: srv}},
		F100:     []ContribF100{{CNPJ: cnpj, Oper: "0", Dt: ini, VlOper: d("500"), CSTPIS: "50", BCPIS: d("500"), AliqPIS: d("1.65"), VlPIS: d("8.25"), CSTCofins: "50", BCCofins: d("500"), AliqCof: d("7.6"), VlCofins: d("38.00"), Nat: "05", CodCta: "4.1.01", Desc: "Aluguel da loja"}},
		Params:   ParamsContrib{CodRecPIS: "691201", CodRecCofins: "585601", NatRec: map[string]string{"04": "401"}, Contas: ContribContas{Receita: "3.1.01", Servicos: "3.1.02", Compras: "1.1.05", Despesa: "4.1.01"}},
	}
}

func TestContribEstruturaEApuracao(t *testing.T) {
	in := entradaContrib()
	// o mês de exemplo mistura receita monofásica e crédito CST 50: só o bloqueio da receita mista é esperado
	if p := ValidarContrib(in); Bloqueantes(p) != 1 || p[len(p)-1].Codigo == "" {
		t.Fatalf("pendências bloqueantes inesperadas: %+v", p)
	}
	r := GerarContrib(in)
	for _, l := range r.Linhas {
		if want, ok := camposContrib[l[0]]; ok && len(l) != want {
			t.Errorf("registro %s tem %d campos, o leiaute pede %d: %v", l[0], len(l), want, l)
		} else if !ok {
			t.Errorf("registro %s sem contagem de campos no teste", l[0])
		}
	}
	if r.Linhas[0][0] != "0000" || r.Linhas[len(r.Linhas)-1][0] != "9999" || r.Linhas[0][1] != "006" {
		t.Fatalf("abertura/fechamento/versão: %v", r.Linhas[0])
	}
	// blocos na ordem 0 A C D F I M P 1 9
	ordem := "0ACDFIMP19"
	ult := -1
	for _, l := range r.Linhas {
		i := strings.IndexByte(ordem, l[0][0])
		if i < ult {
			t.Fatalf("registro %s fora da ordem dos blocos", l[0])
		}
		ult = i
	}
	// X990 e 9900 batem com a contagem
	cont := map[string]int{}
	porBloco := map[byte]int{}
	for _, l := range r.Linhas {
		cont[l[0]]++
		porBloco[l[0][0]]++
	}
	for _, l := range r.Linhas {
		if l[0][1:] == "990" && l[0] != "9990" {
			if l[1] != strconv.Itoa(porBloco[l[0][0]]) {
				t.Errorf("%s diz %s, o bloco tem %d", l[0], l[1], porBloco[l[0][0]])
			}
		}
		if l[0] == "9900" && l[2] != strconv.Itoa(cont[l[1]]) {
			t.Errorf("9900 de %s diz %s, existem %d", l[1], l[2], cont[l[1]])
		}
	}
	if last := r.Linhas[len(r.Linhas)-1]; last[1] != strconv.Itoa(len(r.Linhas)) {
		t.Errorf("9999 diz %s para %d linhas", last[1], len(r.Linhas))
	}
	// apuração do PIS: débito 13,53 (NF-e) + 1,65 (NFC-e) + 33,00 (NFS-e) = 48,18; crédito 6,60 + 8,25 = 14,85
	if got := r.Apuracao.PIS.Contribuicao.StringFixed(2); got != "48.18" {
		t.Errorf("contribuição de PIS %s", got)
	}
	if got := r.Apuracao.PIS.Credito.StringFixed(2); got != "14.85" {
		t.Errorf("crédito de PIS %s", got)
	}
	if got := r.Apuracao.PIS.Recolher.StringFixed(2); got != "33.33" {
		t.Errorf("PIS a recolher %s", got)
	}
	// Cofins: 62,32 + 7,60 + 152,00 = 221,92; crédito 30,40 + 38,00 = 68,40; a recolher 153,52
	if r.Apuracao.Cofins.Contribuicao.StringFixed(2) != "221.92" || r.Apuracao.Cofins.Recolher.StringFixed(2) != "153.52" {
		t.Errorf("Cofins: %+v", r.Apuracao.Cofins)
	}
	if r.Apuracao.PIS.ReceitaNaoTrib.StringFixed(2) != "300.00" {
		t.Errorf("receita não tributada: %v", r.Apuracao.PIS.ReceitaNaoTrib)
	}
	txt := string(r.Conteudo)
	for _, quer := range []string{"|M200|48,18|14,85|0,00|33,33|0,00|0,00|33,33|0,00|0,00|0,00|0,00|33,33|", "|M205|08|691201|33,33|", "|M605|08|585601|153,52|",
		"|M105|01|50|400,00|", "|M105|05|50|500,00|", "|M410|401|300,00|3.1.01||", "|C175|5102|", "|0110|1|1|1||"} {
		if !strings.Contains(txt, quer) {
			t.Errorf("faltou %q no arquivo", quer)
		}
	}
	if cont["C175"] != 1 || cont["C170"] != 3 || cont["A170"] != 1 || cont["F100"] != 1 || cont["M210"] != 1 || cont["M410"] != 1 || cont["1100"] != 0 {
		t.Errorf("contagens: %v", cont)
	}
	if strings.Contains(txt, "\n") && strings.Count(txt, "\r\n") != strings.Count(txt, "\n") {
		t.Error("fim de linha deve ser CRLF")
	}
}

func TestContribCreditoMaiorQueDebitoGeraSaldoEUsaSaldoAnterior(t *testing.T) {
	in := entradaContrib()
	// só crédito: tira vendas e serviços
	in.Docs = in.Docs[len(in.Docs)-1:]
	in.Servicos = nil
	r := GerarContrib(in)
	if r.Apuracao.PIS.Contribuicao.Sign() != 0 || r.Apuracao.PIS.Recolher.Sign() != 0 {
		t.Fatalf("sem débito não há a recolher: %+v", r.Apuracao.PIS)
	}
	if len(r.Apuracao.PIS.Saldos) != 1 || r.Apuracao.PIS.Saldos[0].Disponivel.StringFixed(2) != "14.85" || r.Apuracao.PIS.Saldos[0].Periodo != "102026" {
		t.Fatalf("saldo a levar: %+v", r.Apuracao.PIS.Saldos)
	}
	if r.Contagem["1100"] != 1 || r.Contagem["1500"] != 1 || r.Contagem["M205"] != 0 {
		t.Errorf("contagem: %v", r.Contagem)
	}
	for _, l := range r.Linhas {
		if l[0] == "M100" && (l[12] != "1" || l[13] != "0,00" || l[14] != "14,85") {
			t.Errorf("M100 com saldo: %v", l)
		}
	}
	// mês seguinte: com débito, usa o saldo antigo e o crédito do período
	in2 := entradaContrib()
	in2.Ini, in2.Fim = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	in2.Params.SaldosPIS = r.Apuracao.PIS.Saldos
	r2 := GerarContrib(in2)
	if r2.Apuracao.PIS.CreditoAnterior.StringFixed(2) != "14.85" || r2.Apuracao.PIS.Recolher.StringFixed(2) != "18.48" {
		t.Errorf("PIS com saldo anterior: %+v", r2.Apuracao.PIS)
	}
	var achou bool
	for _, l := range r2.Linhas {
		if l[0] == "1100" && l[1] == "102026" && l[11] == "14,85" && l[12] == "14,85" && l[17] == "0,00" {
			achou = true
		}
	}
	if !achou {
		t.Errorf("1100 do saldo anterior ausente")
	}
}

func TestContribValidacoes(t *testing.T) {
	in := entradaContrib()
	in.Params.NatRec = nil
	in.Docs[0].Itens[0].CSTPIS = "05"
	in.Docs[0].Itens[0].CSTCofins = "05"
	in.Docs[4].Itens[0].CSTPIS = "53"
	in.Docs[4].Itens[0].CSTCofins = "53"
	in.Contador.CRC = ""
	p := ValidarContrib(in)
	achou := map[string]bool{}
	for _, x := range p {
		achou[x.Codigo] = true
	}
	for _, cod := range []string{"nat_rec", "receita_cst", "credito_cst", "contador_crc"} {
		if !achou[cod] {
			t.Errorf("faltou a pendência %s: %+v", cod, p)
		}
	}
	// 05 vendeu CST fora do escopo; 04 sem natureza
	if Bloqueantes(p) < 4 {
		t.Errorf("bloqueantes: %d", Bloqueantes(p))
	}
	// sem contas, avisa
	in = entradaContrib()
	in.Params.Contas = ContribContas{}
	ok := false
	for _, x := range ValidarContrib(in) {
		if x.Codigo == "cod_cta" && x.Gravidade == Aviso {
			ok = true
		}
	}
	if !ok {
		t.Error("deveria avisar a falta de COD_CTA")
	}
}

func TestContribReceitaMistaBloqueiaAteTerRateio(t *testing.T) {
	in := entradaContrib()
	achou := false
	for _, x := range ValidarContrib(in) {
		if x.Codigo == "receita_mista" && x.Gravidade == Bloqueante {
			achou = true
		}
	}
	if !achou {
		t.Fatal("receita monofásica com crédito CST 50 deve bloquear")
	}
	// sem a venda monofásica não há mistura: nada bloqueia
	in.Docs = append(in.Docs[:1:1], in.Docs[2:]...)
	if p := ValidarContrib(in); Bloqueantes(p) != 0 {
		t.Fatalf("sem receita mista não deveria bloquear: %+v", p)
	}
}

func TestContribCompetencia2027Bloqueia(t *testing.T) {
	in := entradaContrib()
	in.Docs = in.Docs[:1]
	in.Servicos, in.F100 = nil, nil
	in.Ini, in.Fim = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	achou := false
	for _, x := range ValidarContrib(in) {
		achou = achou || (x.Codigo == "competencia_2027" && x.Gravidade == Bloqueante)
	}
	if !achou {
		t.Fatal("receita em 2027 deve bloquear")
	}
	// sem movimento em 2027 só controla saldos: não bloqueia
	in.Docs = nil
	for _, x := range ValidarContrib(in) {
		if x.Codigo == "competencia_2027" {
			t.Fatal("sem movimento não bloqueia")
		}
	}
}

func TestContribAvisosIcmsEF100(t *testing.T) {
	in := entradaContrib()
	in.Docs[0].Itens[0].BCPIS, in.Docs[0].Itens[0].BCCofins = d("1000"), d("1000")
	in.Docs = in.Docs[:1] // sem mistura de receita
	in.F100 = append(in.F100, ContribF100{CNPJ: in.Estabs[0].CNPJ, Oper: "0", Dt: in.Ini, VlOper: d("100"), CSTPIS: "50", BCPIS: d("100"), AliqPIS: d("1.65"), VlPIS: d("1.65"),
		CSTCofins: "50", BCCofins: d("100"), AliqCof: d("7.6"), VlCofins: d("7.60"), Nat: "04", CodCta: "4.1.02", Desc: "Energia"},
		ContribF100{CNPJ: in.Estabs[0].CNPJ, Oper: "0", Dt: in.Ini, VlOper: d("100"), CSTPIS: "50", BCPIS: d("100"), AliqPIS: d("1.65"), VlPIS: d("1.65"),
			CSTCofins: "50", BCCofins: d("100"), AliqCof: d("7.6"), VlCofins: d("7.60"), Nat: "07", CodCta: "4.1.03", Desc: "Frete na venda"})
	achou := map[string]bool{}
	for _, x := range ValidarContrib(in) {
		achou[x.Codigo] = true
		if x.Gravidade == Bloqueante {
			t.Errorf("bloqueio inesperado: %+v", x)
		}
	}
	for _, c := range []string{"icms_na_base", "f100_energia", "f100_frete"} {
		if !achou[c] {
			t.Errorf("faltou o aviso %s", c)
		}
	}
}

func TestContribM105DescCredNatureza13(t *testing.T) {
	in := entradaContrib()
	in.F100[0].Nat = "13"
	r := GerarContrib(in)
	for _, l := range r.Linhas {
		if (l[0] == "M105" || l[0] == "M505") && l[1] == "13" && l[9] == "" {
			t.Errorf("%s com NAT 13 sem DESC_CRED: %v", l[0], l)
		}
	}
	achou := false
	for _, l := range r.Linhas {
		achou = achou || (l[0] == "M105" && l[1] == "13" && l[9] == "Outras operações com direito a crédito")
	}
	if !achou {
		t.Error("M105 de NAT 13 ausente")
	}
}

func TestCreditoCompra(t *testing.T) {
	basica := func(ncm, p, c string, ap, ac string, simples bool) (bool, string) {
		return CreditoCompra(ncm, p, c, d(ap), d(ac), simples)
	}
	casos := []struct {
		nome    string
		ncm     string
		p, c    string
		ap, ac  string
		simples bool
		quer    bool
		motivo  string
	}{
		{"arroz tributado", "10063021", "01", "01", "1.65", "7.6", false, true, ""},
		{"pneu monofásico (NCM) mesmo com CST 01", "40111000", "01", "01", "1.65", "7.6", false, false, SemCreditoMonofasico},
		{"medicamento", "30049099", "01", "01", "2.1", "9.9", false, false, SemCreditoMonofasico},
		{"alíquota maior que a básica", "10063021", "01", "01", "2.1", "9.9", false, false, SemCreditoAliquotaMaior},
		{"CST 04 do fornecedor", "10063021", "04", "04", "0", "0", false, false, SemCreditoCST},
		{"Simples com CST 49", "10063021", "49", "49", "0", "0", true, true, ""},
		{"Simples com CST 99", "10063021", "99", "99", "0", "0", true, true, ""},
		{"Simples monofásico (NCM)", "40111000", "49", "49", "0", "0", true, false, SemCreditoMonofasico},
		{"Simples com CST 04", "10063021", "04", "04", "0", "0", true, false, SemCreditoCST},
		{"alíquotas menores (presumido) creditam", "10063021", "01", "01", "0.65", "3", false, true, ""},
	}
	for _, c := range casos {
		got, motivo := basica(c.ncm, c.p, c.c, c.ap, c.ac, c.simples)
		if got != c.quer || motivo != c.motivo {
			t.Errorf("%s: credita=%v motivo=%q, quer %v %q", c.nome, got, motivo, c.quer, c.motivo)
		}
	}
	if m, fonte := NCMMonofasico("4011.10.00"); !m || fonte == "" {
		t.Error("NCM com pontos deve casar")
	}
	if m, _ := NCMMonofasico(""); m {
		t.Error("NCM vazio não é monofásico")
	}
}
