package contabilidade

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/platform/texto"
)

var golden = os.Getenv("ATUALIZAR_GOLDEN") != ""

func comparaGolden(t *testing.T, nome string, got []byte) {
	t.Helper()
	p := "testdata/" + nome
	if golden {
		if err := os.WriteFile(p, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(got) {
		t.Errorf("%s difere do golden.\n--- got ---\n%q\n--- want ---\n%q", nome, got, want)
	}
}

var (
	lojaA    = uuid.MustParse("00000000-0000-4000-8000-0000000000a1")
	lojaB    = uuid.MustParse("00000000-0000-4000-8000-0000000000b2")
	centroX  = uuid.MustParse("00000000-0000-4000-8000-0000000000c1")
	dataTest = func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
)

func lancsDeTeste() []lancamento {
	return []lancamento{
		{Data: dataTest(5), Tipo: lancPagar, Deb: contaLanc{Cod: "4.1.01", Rotulo: "x"}, Cred: contaLanc{Cod: "1.1.01", Rotulo: "y"}, Valor: decimal.RequireFromString("1500.5"), Hist: "Aluguel | outubro", Doc: "101", LojaID: &lojaA, CentroID: &centroX, CentroLado: "D"},
		{Data: dataTest(7), Tipo: lancReceber, Deb: contaLanc{Cod: "1.1.01"}, Cred: contaLanc{Cod: "3.1.01"}, Valor: decimal.RequireFromString("320"), Hist: "=HYPERLINK(\"http://x\") Venda, balcão", Doc: "102", LojaID: &lojaB, CentroID: &centroX, CentroLado: "C"},
		{Data: dataTest(9), Tipo: lancNotaSaida, Deb: contaLanc{Cod: "1.1.02"}, Cred: contaLanc{Cod: "3.1.02"}, Valor: decimal.RequireFromString("200.00"), Hist: "Venda de mercadorias — ação", Doc: "55/1/77", LojaID: &lojaA},
		{Data: dataTest(10), Tipo: lancNotaEntrada, Deb: contaLanc{Cod: "1.1.05"}, Cred: contaLanc{Cod: "2.1.01"}, Valor: decimal.RequireFromString("100"), Hist: "Compra de Fornecedor", Doc: "1/9", LojaID: &lojaA},
	}
}

func cfgDeTeste() ContabLayoutConfig {
	c := configVazia()
	c.Usuario = "CONTADOR"
	c.Historicos = ContabHistoricos{Pagar: 3, Receber: 4, NotaSaida: 5}
	c.Filiais = map[string]int{lojaB.String(): 2}
	c.Centros = map[string]int{centroX.String(): 12}
	c.Reduzidos = map[string]string{"4.1.01": "41", "1.1.01": "11", "3.1.01": "31", "1.1.02": "12", "3.1.02": "32", "1.1.05": "15", "2.1.01": "21"}
	return c
}

func TestLayoutDominioGolden(t *testing.T) {
	ls, pend := resolverLayout(LayoutDominio, cfgDeTeste(), lancsDeTeste(), map[string]bool{}, "12345678000199")
	if sped.Bloqueantes(pend) != 0 {
		t.Fatalf("pendências: %+v", pend)
	}
	txt := renderDominio("12345678000199", "CONTADOR", ls)
	b, _ := texto.Windows1252(txt)
	comparaGolden(t, "dominio.golden.txt", b)
}

func TestLayoutAlterdataGolden(t *testing.T) {
	ls, pend := resolverLayout(LayoutAlterdata, cfgDeTeste(), lancsDeTeste(), map[string]bool{}, "")
	if sped.Bloqueantes(pend) != 0 {
		t.Fatalf("pendências: %+v", pend)
	}
	b, _ := texto.Windows1252(renderAlterdata(ls))
	comparaGolden(t, "alterdata.golden.txt", b)
}

// Windows-1252: acento sai em um byte, o que não existe vira «?», e nenhum arquivo é UTF-8.
func TestLayoutCodificacao(t *testing.T) {
	b, trocados := texto.Windows1252("ação – “x” 日")
	if trocados != 1 {
		t.Errorf("caracteres trocados: %d", trocados)
	}
	if strings.Contains(string(b), "\xc3") {
		t.Fatalf("parece UTF-8: %x", b)
	}
	if b[0] != 'a' || b[1] != 0xe7 || b[2] != 0xe3 || b[3] != 'o' {
		t.Errorf("ç ã devem ser 0xE7 0xE3: %x", b)
	}
	if !strings.HasSuffix(string(b), "?") {
		t.Errorf("caractere fora do Windows-1252 vira ?: %q", b)
	}
	if b2, n := texto.Windows1252("– “"); string(b2) != "\x96 \x93" || n != 0 {
		t.Errorf("travessão e aspas curvas existem no Windows-1252")
	}
}

// O aviso de caracteres substituídos sai junto do arquivo (só se sabe depois de converter) e não bloqueia.
func TestLayoutAvisaCaracteresSubstituidos(t *testing.T) {
	ls, _ := resolverLayout(LayoutAlterdata, cfgDeTeste(), lancsDeTeste(), nil, "")
	if _, _, pend := montarLayout(LayoutAlterdata, "", "", ls, nil); len(pend) != 0 {
		t.Fatalf("sem caractere fora do Windows-1252 não há aviso: %+v", pend)
	}
	ls[0].Hist = "Frete 日本"
	b, formato, pend := montarLayout(LayoutAlterdata, "", "", ls, nil)
	if len(pend) != 1 || pend[0].Codigo != "caracteres_substituidos" || pend[0].Gravidade != sped.Aviso || !strings.Contains(pend[0].Texto, "2 caractere(s)") {
		t.Fatalf("faltou o aviso: %+v", pend)
	}
	if !strings.Contains(string(b), "Frete ??") || !strings.HasPrefix(formato, "Alterdata") {
		t.Errorf("arquivo: %q (%s)", b, formato)
	}
}

// TXT: sem o separador «|», sem aspas, sem caracteres de controle e em uma linha. A guarda de fórmula é só do CSV: o apóstrofo
// não vai para o histórico do contador.
func TestLayoutTextoSeguro(t *testing.T) {
	for _, c := range []struct{ in, quer string }{
		{"=1+1", "=1+1"}, {"+55", "+55"}, {"-x", "-x"}, {"@soma", "@soma"},
		{"a|b\r\nc\td\"e\x00f\x7fg", "a b c d e f g"}, {"  muitos   espaços ", "muitos espaços"},
	} {
		if got := limpar(c.in); got != c.quer {
			t.Errorf("limpar(%q) = %q, quer %q", c.in, got, c.quer)
		}
	}
	if n := len([]rune(limpar(strings.Repeat("a", 400)))); n != maxComplemento {
		t.Errorf("limite do complemento: %d", n)
	}
	ls, _ := resolverLayout(LayoutAlterdata, cfgDeTeste(), lancsDeTeste(), nil, "")
	for _, l := range strings.Split(strings.TrimSuffix(renderAlterdata(ls), "\r\n"), "\r\n") {
		if strings.Count(l, `"`) != 20 {
			t.Errorf("aspas fora do lugar: %s", l)
		}
	}
	// o CSV do mapeamento (o do de-para, com a coluna do reduzido) segue com a guarda de fórmula
	d := ContabDePara{Contas: []ContabDeParaLinha{{Origem: "plano_conta", Codigo: "1.01", Nome: "Caixa", CodCta: "10"}}}
	got := string(montarCSVDePara(d, colunaCSV{"codigo_reduzido", func(string) string { return "=1+1" }}))
	if quer := "\xEF\xBB\xBForigem;codigo_erp;nome_erp;cod_cta;nome_cta;codigo_reduzido\nplano_conta;1.01;Caixa;10;;'=1+1\n"; got != quer {
		t.Errorf("CSV do mapeamento:\n%q\nquer\n%q", got, quer)
	}
}

// Débitos = créditos: cada lançamento é uma partida simples, e o arquivo do Domínio traz a mesma soma nos 6100 e a do rateio nos 6110.
func TestLayoutTotaisBalanceiam(t *testing.T) {
	ls, _ := resolverLayout(LayoutDominio, cfgDeTeste(), lancsDeTeste(), nil, "12345678000199")
	var soma, rateio decimal.Decimal
	var n6000, n6100 int
	for _, l := range strings.Split(strings.TrimSuffix(renderDominio("12345678000199", "", ls), "\r\n"), "\r\n") {
		f := strings.Split(l, "|")
		switch f[1] {
		case "6000":
			n6000++
		case "6100":
			n6100++
			soma = soma.Add(decimal.RequireFromString(strings.ReplaceAll(f[5], ",", ".")))
			if f[3] == "" || f[4] == "" {
				t.Errorf("6100 sem conta: %s", l)
			}
		case "6110":
			rateio = rateio.Add(decimal.RequireFromString(strings.ReplaceAll(f[4], ",", ".")))
		}
	}
	if n6000 != 4 || n6100 != 4 || soma.StringFixed(2) != "2120.50" || rateio.StringFixed(2) != "1820.50" {
		t.Errorf("6000=%d 6100=%d soma=%s rateio=%s", n6000, n6100, soma, rateio)
	}
}

func TestLayoutPendencias(t *testing.T) {
	cfg := cfgDeTeste()
	ls := lancsDeTeste()
	ls[0].Deb = contaLanc{Rotulo: "4.9 Sem de-para"}           // sem de-para
	ls[1].Cred = contaLanc{Cod: "ABC-9"}                       // código sem reduzido numérico
	_, pend := resolverLayout(LayoutDominio, cfg, ls, nil, "") // e sem CNPJ
	cods := map[string]string{}
	for _, p := range pend {
		cods[p.Codigo] = p.Gravidade
	}
	for _, c := range []string{"conta_sem_depara", "conta_sem_reduzido", "sem_cnpj"} {
		if cods[c] != sped.Bloqueante {
			t.Errorf("%s deveria bloquear: %v", c, cods)
		}
	}
	if cods["sem_historico_padrao"] != sped.Aviso || cods["loja_sem_filial"] != sped.Aviso {
		t.Errorf("avisos: %v", cods)
	}
	// valor zero ou negativo fica fora e avisa
	zero := lancsDeTeste()
	zero[0].Valor = decimal.Zero
	zero[1].Valor = decimal.NewFromInt(-5)
	ls2, p2 := resolverLayout(LayoutAlterdata, cfg, zero, nil, "")
	if len(ls2) != 2 {
		t.Errorf("linhas com valor: %d", len(ls2))
	}
	achou := false
	for _, p := range p2 {
		achou = achou || (p.Codigo == "valor_zerado" && p.Gravidade == sped.Aviso)
	}
	if !achou {
		t.Errorf("faltou o aviso valor_zerado: %+v", p2)
	}
	if _, p := resolverLayout(LayoutAlterdata, cfg, nil, nil, ""); len(p) != 1 || p[0].Codigo != "sem_lancamentos" {
		t.Errorf("sem lançamentos: %+v", p)
	}
	// código do de-para já numérico vale sem o reduzido
	if reduzidoDe(configVazia(), "1234") != "1234" || reduzidoDe(configVazia(), "1.2") != "" {
		t.Error("reduzidoDe")
	}
}
