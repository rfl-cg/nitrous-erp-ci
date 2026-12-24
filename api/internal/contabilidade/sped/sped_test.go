package sped

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// camposPorRegistro é o número de campos (contando o próprio REG) de cada registro, conforme o Guia Prático da EFD ICMS/IPI 3.2.2.
var camposPorRegistro = map[string]int{
	"0000": 15, "0001": 2, "0500": 7, "0005": 10, "0100": 14, "0150": 13, "0190": 3, "0200": 13, "0990": 2,
	"C001": 2, "C100": 29, "C170": 38, "C190": 12, "C990": 2,
	"D001": 2, "D990": 2, "E001": 2, "E100": 3, "E110": 15, "E116": 10, "E990": 2,
	"G001": 2, "G990": 2, "H001": 2, "H005": 4, "H010": 11, "H990": 2, "K001": 2, "K990": 2,
	"1001": 2, "1010": 14, "1990": 2, "9001": 2, "9900": 3, "9990": 2, "9999": 2,
}

func entradaModelo() Entrada {
	ini := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	fim := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	chave := strings.Repeat("1", 44)
	item := ItemDoc{Num: 1, CodItem: "A1", Descr: "Arroz tipo 1 - ação", Unid: "UN", Qtd: d("2"), VlItem: d("100"), CST: "000", CFOP: "5102", BC: d("100"), Aliq: d("18"), Vl: d("18"),
		CSTPIS: "01", BCPIS: d("100"), AliqPIS: d("1.65"), VlPIS: d("1.65"), CSTCofins: "01", BCCofins: d("100"), AliqCofins: d("7.6"), VlCofins: d("7.60")}
	entradaItem := item
	entradaItem.CFOP, entradaItem.CST = "1102", "000"
	return Entrada{Ini: ini, Fim: fim,
		Estab:         Estabelecimento{Nome: "Loja Teste Ltda", CNPJ: "11222333000181", UF: "BA", IE: "123456", CodMun: "2927408", CRT: 3},
		Contador:      Contador{Nome: "Contador Teste", CPF: "11144477735", CRC: "BA-000123"},
		Participantes: []Participante{{Cod: "11222333000181", Nome: "Cliente | Teste", CNPJ: "11222333000181", IE: "99", CodMun: "2927408"}, {Cod: "44555666000100", Nome: "Fornecedor", CNPJ: "44555666000100", IE: "5", CodMun: "2927408"}},
		Produtos:      []Produto{{Cod: "A1", Descr: "Arroz", Unid: "UN", NCM: "10063021"}},
		Docs: []Documento{
			{Oper: "1", Emit: "0", CodPart: "11222333000181", Mod: "55", Sit: "00", Ser: "1", Num: "10", Chave: chave, DtDoc: ini, VlDoc: d("100"), VlMerc: d("100"), IndFrt: "9", BCICMS: d("100"), ICMS: d("18"), Itens: []ItemDoc{item}},
			{Oper: "1", Emit: "0", Mod: "55", Sit: "02", Ser: "1", Num: "11", Chave: chave},
			{Oper: "0", Emit: "1", CodPart: "44555666000100", Mod: "55", Sit: "00", Ser: "1", Num: "20", Chave: strings.Repeat("2", 44), DtDoc: ini, VlDoc: d("100"), VlMerc: d("100"), IndFrt: "9", BCICMS: d("100"), ICMS: d("18"), Itens: []ItemDoc{entradaItem}},
		},
		Inventario: &Inventario{Data: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), Motivo: "01", Itens: []ItemInventario{{Cod: "A1", Unid: "UN", Qtd: d("3"), VlUnit: d("4.5"), VlItem: d("13.5")}}},
		ICMS:       ParamsICMS{SaldoCredorAnterior: d("0")},
	}
}

func TestGerarEstruturaDoArquivo(t *testing.T) {
	r := Gerar(entradaModelo())
	// campos de cada registro conforme o leiaute
	for _, l := range r.Linhas {
		if want, ok := camposPorRegistro[l[0]]; ok && len(l) != want {
			t.Errorf("registro %s tem %d campos, o leiaute pede %d: %v", l[0], len(l), want, l)
		}
	}
	// abre com 0000, fecha com 9999; linhas em ordem de bloco
	if r.Linhas[0][0] != "0000" || r.Linhas[len(r.Linhas)-1][0] != "9999" {
		t.Fatalf("abertura e fechamento: %v ... %v", r.Linhas[0], r.Linhas[len(r.Linhas)-1])
	}
	if got := r.Linhas[0][1]; got != "020" {
		t.Errorf("COD_VER de 2026 deve ser 020, veio %s", got)
	}
	// totais X990 = linhas do bloco; 9999 = linhas do arquivo; 9900 bate com a contagem real de cada registro
	porBloco := map[byte]int{}
	for _, l := range r.Linhas {
		porBloco[l[0][0]]++
	}
	for _, l := range r.Linhas {
		if len(l[0]) == 4 && l[0][1:] == "990" && l[0][0] != '9' {
			if l[1] != strconv.Itoa(porBloco[l[0][0]]) {
				t.Errorf("%s = %s, o bloco tem %d linhas", l[0], l[1], porBloco[l[0][0]])
			}
		}
	}
	if r.Linhas[len(r.Linhas)-1][1] != strconv.Itoa(len(r.Linhas)) {
		t.Errorf("9999 = %s, o arquivo tem %d linhas", r.Linhas[len(r.Linhas)-1][1], len(r.Linhas))
	}
	for _, l := range r.Linhas {
		if l[0] == "9900" && l[2] != strconv.Itoa(r.Contagem[l[1]]) {
			t.Errorf("9900 de %s diz %s, existem %d", l[1], l[2], r.Contagem[l[1]])
		}
	}
	if r.Contagem["9900"] != len(r.Contagem) {
		t.Errorf("deve haver um 9900 por registro distinto: %d x %d", r.Contagem["9900"], len(r.Contagem))
	}
	// 9990 = linhas do bloco 9
	for _, l := range r.Linhas {
		if l[0] == "9990" && l[1] != strconv.Itoa(porBloco['9']) {
			t.Errorf("9990 = %s, o bloco 9 tem %d", l[1], porBloco['9'])
		}
	}
	// C170 só nas entradas; C190 em toda nota que movimenta; nota cancelada só com os campos de identificação
	if r.Contagem["C170"] != 1 || r.Contagem["C190"] != 2 || r.Contagem["C100"] != 3 {
		t.Errorf("contagens de C: %v", r.Contagem)
	}
	for _, l := range r.Linhas {
		if l[0] == "C100" && l[5] == "02" {
			for i, c := range l[9:] {
				if c != "" {
					t.Errorf("C100 cancelada com o campo %d preenchido: %q", i+9, c)
				}
			}
		}
	}
}

func TestApuracaoEBlocoE(t *testing.T) {
	in := entradaModelo()
	in.Docs[2].Itens[0].Vl = d("5") // crédito 5, débito 18
	in.ICMS = ParamsICMS{CodReceita: "0806", Vencimento: time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)}
	r := Gerar(in)
	if !r.Apuracao.Debitos.Equal(d("18")) || !r.Apuracao.Creditos.Equal(d("5")) || !r.Apuracao.ICMSRecolher.Equal(d("13")) {
		t.Fatalf("apuração: %+v", r.Apuracao)
	}
	var e110, e116 []string
	for _, l := range r.Linhas {
		if l[0] == "E110" {
			e110 = l
		}
		if l[0] == "E116" {
			e116 = l
		}
	}
	if e110[1] != "18,00" || e110[5] != "5,00" || e110[10] != "13,00" || e110[12] != "13,00" || e110[13] != "0,00" {
		t.Errorf("E110: %v", e110)
	}
	if e116 == nil || e116[2] != "13,00" || e116[3] != "09112026" || e116[4] != "0806" || e116[9] != "102026" {
		t.Errorf("E116: %v", e116)
	}
	// saldo credor: sem E116, saldo a transportar
	in.Docs[2].Itens[0].Vl = d("30")
	r = Gerar(in)
	if r.Contagem["E116"] != 0 || !r.Apuracao.SaldoCredorTransportar.Equal(d("12")) {
		t.Errorf("saldo credor: %+v E116=%d", r.Apuracao, r.Contagem["E116"])
	}
}

func TestFormatoDoArquivo(t *testing.T) {
	r := Gerar(entradaModelo())
	b := r.Conteudo
	// CR LF em toda linha, cada linha começa e termina com «|», sem LF solto
	if bytes.Count(b, []byte("\r\n")) != len(r.Linhas) || bytes.Count(b, []byte("\n")) != len(r.Linhas) {
		t.Fatal("toda linha termina em CR LF")
	}
	for _, l := range strings.Split(strings.TrimSuffix(string(b), "\r\n"), "\r\n") {
		if !strings.HasPrefix(l, "|") || !strings.HasSuffix(l, "|") {
			t.Fatalf("linha fora do formato: %q", l)
		}
	}
	// ISO-8859-1: «ç» e «ã» viram um byte cada (0xE7 e 0xE3); nada de UTF-8 de dois bytes
	if !bytes.Contains(b, []byte("a\xe7\xe3o")) || bytes.Contains(b, []byte("\xc3")) {
		t.Errorf("a descrição deveria sair em ISO-8859-1: %q", b[bytes.Index(b, []byte("|0200|")):][:60])
	}
	// o separador dentro do texto não quebra o registro («Cliente | Teste»)
	if !bytes.Contains(b, []byte("|Cliente Teste|")) {
		t.Error("barra vertical dentro do nome precisa sair do texto")
	}
	// decimal com vírgula, data ddmmaaaa
	if !bytes.Contains(b, []byte("|01102026|")) || !bytes.Contains(b, []byte("|18,00|")) {
		t.Error("data ddmmaaaa e decimal com vírgula")
	}
	// determinístico: mesma entrada, mesmo arquivo (byte a byte)
	if Gerar(entradaModelo()).SHA256 != r.SHA256 {
		t.Error("o arquivo precisa ser reprodutível")
	}
}

func TestVersaoDoLeiaute(t *testing.T) {
	for ano, want := range map[int]string{2025: "019", 2026: "020", 2027: "021"} {
		if got, _ := VersaoLeiaute(time.Date(ano, 3, 1, 0, 0, 0, 0, time.UTC)); got != want {
			t.Errorf("%d: %s, esperado %s", ano, got, want)
		}
	}
}

func TestValidarPendencias(t *testing.T) {
	in := entradaModelo()
	if n := Bloqueantes(Validar(in)); n != 0 {
		t.Fatalf("entrada modelo não deveria bloquear: %+v", Validar(in))
	}
	in.Participantes[1].CodMun = ""
	in.Participantes[1].IE = ""
	in.Produtos[0].NCM = ""
	in.Docs[0].Itens[0].CFOP = ""
	in.Docs[2].Itens = nil
	cods := map[string]bool{}
	for _, p := range Validar(in) {
		cods[p.Codigo] = true
	}
	for _, c := range []string{"part_municipio", "part_ie", "item_ncm", "doc_cfop", "doc_sem_itens"} {
		if !cods[c] {
			t.Errorf("faltou a pendência %s: %v", c, cods)
		}
	}
	in = entradaModelo()
	in.Docs[0].Itens[0].CST = "010"
	var st bool
	for _, p := range Validar(in) {
		st = st || (p.Codigo == "doc_st" && p.Gravidade == Bloqueante)
	}
	if !st {
		t.Error("venda com ST (CST 010) deve bloquear: bloco E200 fora do escopo")
	}
	in = entradaModelo()
	in.Inventario.Itens[0].VlUnit = decimal.Zero
	var inv bool
	for _, p := range Validar(in) {
		inv = inv || p.Codigo == "inv_sem_custo"
	}
	if !inv {
		t.Error("inventário sem custo deve bloquear")
	}
}

// 0500 (7 campos no Guia Prático EFD ICMS/IPI 3.1.8) só para as contas que algum C170 cita.
func TestZeroQuinhentosSoParaContaCitadaNoC170(t *testing.T) {
	conta := func(in Entrada) []string {
		var out []string
		for _, l := range Gerar(in).Linhas {
			if l[0] == "0500" {
				out = append(out, strings.Join(l, "|"))
			}
		}
		return out
	}
	in := entradaModelo()
	in.ContaSaida, in.ContaEntrada = "3.1.01", "1.1.05"
	// sem C170 nas saídas (ItensDeSaida desligado): só a conta de compras da entrada é citada
	l := conta(in)
	if len(l) != 1 || !strings.Contains(l[0], "|1.1.05|") || len(strings.Split(l[0], "|")) != 7 {
		t.Fatalf("0500 esperado só da conta de compras, com 7 campos: %v", l)
	}
	in.ItensDeSaida = true
	if l = conta(in); len(l) != 2 {
		t.Fatalf("com C170 nas saídas as duas contas são citadas: %v", l)
	}
	in.Docs = nil
	if l = conta(in); len(l) != 0 {
		t.Fatalf("sem C170 não há 0500: %v", l)
	}
}
