package sped

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func dd(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestVersaoPorPeriodo(t *testing.T) {
	for ano, want := range map[int]string{2026: "020", 2027: "021"} {
		if v, err := Versao(time.Date(ano, 3, 1, 0, 0, 0, 0, time.UTC)); err != nil || v != want {
			t.Fatalf("%d: %s %v, esperado %s", ano, v, err, want)
		}
	}
	if _, err := Versao(time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("2028 ainda não tem leiaute")
	}
}

// Contagem de campos por registro conforme o manual (021) e o 020 sem as inclusões do Anexo I da NT 2026.001.
func TestEsquemaDosRegistros(t *testing.T) {
	for reg, n021 := range map[string]int{"0000": 15, "0100": 14, "0150": 13, "C100": 29, "C170": 38, "C190": 12, "E110": 15, "E116": 10, "C115": 10, "C175": 5, "1320": 11,
		"C180": 12, "C197": 9, "C597": 9, "D197": 9, "D737": 9, "E111": 5, "E220": 5, "1921": 5} {
		c21, ok := Registro("021", reg)
		c20, _ := Registro("020", reg)
		if !ok || len(c21) != n021 {
			t.Fatalf("%s no 021: %d campos, esperado %d", reg, len(c21), n021)
		}
		want20 := n021
		if _, inclui := inclusoes021[reg]; inclui {
			want20--
		}
		if len(c20) != want20 {
			t.Fatalf("%s no 020: %d campos, esperado %d", reg, len(c20), want20)
		}
	}
	// IND_BENEFICIO (N 001) e COD_PROD (C 60) só no 021.
	for reg, campo := range inclusoes021 {
		for versao, deve := range map[string]bool{"020": false, "021": true} {
			cs, _ := Registro(versao, reg)
			achou := false
			for _, c := range cs {
				if c.Nome == campo {
					achou = true
					if campo == "IND_BENEFICIO" && (c.Tipo != 'N' || c.Tam != 1) || campo == "COD_PROD" && (c.Tipo != 'C' || c.Tam != 60) {
						t.Fatalf("%s.%s: tipo/tamanho %c %d", reg, campo, c.Tipo, c.Tam)
					}
				}
			}
			if achou != deve {
				t.Fatalf("%s.%s no leiaute %s: presente=%v", reg, campo, versao, achou)
			}
		}
	}
	// CNPJ e chaves são alfanuméricos (C) desde o 020; o CPF segue numérico.
	for reg, nome := range map[string]string{"0000": "CNPJ", "0100": "CNPJ", "0150": "CNPJ", "C115": "CNPJ_COL", "C175": "CNPJ", "1320": "CNPJ_INTERV", "C100": "CHV_NFE"} {
		for _, v := range []string{"020", "021"} {
			cs, _ := Registro(v, reg)
			for _, c := range cs {
				if c.Nome == nome && c.Tipo != 'C' {
					t.Fatalf("%s.%s no %s deve ser C", reg, nome, v)
				}
			}
		}
	}
}

func TestValidarLinha(t *testing.T) {
	// CNPJ alfanumérico (tipo C) aceito nos dois leiautes.
	for _, v := range []string{"020", "021"} {
		if err := ValidarLinha(v, "|0150|F1|Fornecedor|1058|12ABC34500DE01||123|3550308||||||"); err != nil {
			t.Fatalf("%s: %v", v, err)
		}
	}
	for nome, linha := range map[string]string{
		"campo a menos":   "|0001|",
		"campo a mais":    "|0001|0|0|",
		"CNPJ curto":      "|0150|F1|Fornecedor|1058|123||123|3550308|||||",
		"valor com ponto": "|C990|1.5|",
		"sem pipe final":  "|0001|0",
	} {
		if err := ValidarLinha("021", linha); err == nil {
			t.Fatalf("%s deveria falhar: %s", nome, linha)
		}
	}
	// IND_BENEFICIO existe no 021 e sobra no 020.
	e111 := "|E111|MG000001|Ajuste|10,00|1|"
	if err := ValidarLinha("021", e111); err != nil {
		t.Fatal(err)
	}
	if err := ValidarLinha("020", e111); err == nil {
		t.Fatal("E111 com IND_BENEFICIO não existe no leiaute 020")
	}
}

func escrituracaoTeste(ano int) Escrituracao {
	ini := time.Date(ano, 3, 1, 0, 0, 0, 0, time.UTC)
	return Escrituracao{
		Inicio: ini, Fim: time.Date(ano, 3, 31, 0, 0, 0, 0, time.UTC),
		Empresa:       Empresa{Nome: "Empresa Teste Ltda", CNPJ: "12ABC34500DE01", UF: "BA", IE: "123456789", CodMun: "2927408", Fantasia: "Teste", CEP: "40000000", Endereco: "Rua A", Numero: "1", Bairro: "Centro", IndAtividade: 1},
		Contabilista:  &Contabilista{Nome: "Contador Teste", CPF: "11144477735", CRC: "BA000000/O", CodMun: "2927408"},
		Participantes: []Participante{{Codigo: "F1", Nome: "Fornecedor Teste", CNPJ: "04221987000125", IE: "123", CodMun: "3550308"}},
		Unidades:      map[string]string{"UN": "Unidade"},
		Itens:         []Item{{Codigo: "P1", Descricao: "Produto 1", Unidade: "UN", NCM: "61091000"}},
		Documentos: []Documento{
			{Saida: true, Participante: "F1", Modelo: "55", Serie: "1", Numero: "10", Chave: "29" + strings.Repeat("1", 42), Emissao: ini, Valor: dd("100"), Mercadorias: dd("100"), BaseICMS: dd("100"), ValorICMS: dd("18"),
				Itens: []ItemDocumento{{Codigo: "P1", Unidade: "UN", CFOP: "5102", CST: "000", Quantidade: dd("2"), Valor: dd("100"), BaseICMS: dd("100"), AliquotaICMS: dd("18"), ValorICMS: dd("18")}}},
			{Participante: "F1", Modelo: "55", Serie: "1", Numero: "20", Chave: "35" + strings.Repeat("2", 42), Emissao: ini, Valor: dd("50"), Mercadorias: dd("50"), BaseICMS: dd("50"), ValorICMS: dd("9"),
				Itens: []ItemDocumento{{Codigo: "P1", Unidade: "UN", CFOP: "1102", CST: "000", Quantidade: dd("1"), Valor: dd("50"), BaseICMS: dd("50"), AliquotaICMS: dd("18"), ValorICMS: dd("9")}}},
		},
		Ajustes: []Ajuste{{Codigo: "BA000001", Descricao: "Ajuste de teste", Valor: dd("1.5"), IndBeneficio: "0"}},
	}
}

// Arquivo completo: Latin-1, CRLF, todas as linhas válidas no leiaute do período e Bloco 9 coerente.
func TestGerarTrocaDeLeiautePorPeriodo(t *testing.T) {
	for ano, versao := range map[int]string{2026: "020", 2027: "021"} {
		b, err := Gerar(escrituracaoTeste(ano))
		if err != nil {
			t.Fatalf("%d: %v", ano, err)
		}
		linhas := strings.Split(strings.TrimSuffix(string(b), "\r\n"), "\r\n")
		if !strings.HasPrefix(linhas[0], "|0000|"+versao+"|0|") || !strings.Contains(string(b), "|12ABC34500DE01|") {
			t.Fatalf("%d: abertura %s", ano, linhas[0])
		}
		if bytes.Contains(b, []byte("\n")) && bytes.Count(b, []byte("\n")) != bytes.Count(b, []byte("\r\n")) {
			t.Fatal("toda quebra de linha deve ser CRLF")
		}
		e111 := ""
		contagem := map[string]int{}
		for _, l := range linhas {
			if err := ValidarLinha(versao, l); err != nil {
				t.Fatalf("%d: %v", ano, err)
			}
			contagem[strings.Split(l, "|")[1]]++
			if strings.HasPrefix(l, "|E111|") {
				e111 = l
			}
		}
		if versao == "021" && e111 != "|E111|BA000001|Ajuste de teste|1,50|0|" {
			t.Fatalf("E111 no %s: %s", versao, e111)
		}
		if versao == "020" && e111 != "|E111|BA000001|Ajuste de teste|1,50|" {
			t.Fatalf("E111 no 020 sem IND_BENEFICIO: %s", e111)
		}
		// Bloco 9: 9900 para cada tipo de registro, 9990 e 9999 conferem.
		for r, n := range contagem {
			if r == "9900" {
				if n != len(contagem) {
					t.Fatalf("9900: %d linhas para %d tipos", n, len(contagem))
				}
				continue
			}
			if !strings.Contains(string(b), "|9900|"+r+"|"+strconv.Itoa(n)+"|") {
				t.Fatalf("falta o 9900 de %s com %d", r, n)
			}
		}
		if last := linhas[len(linhas)-1]; last != "|9999|"+strconv.Itoa(len(linhas))+"|" {
			t.Fatalf("9999: %s para %d linhas", last, len(linhas))
		}
		// E110: débitos 18, créditos 9, a recolher 9 (os ajustes ficam nos E111).
		if !strings.Contains(string(b), "|E110|18,00|0,00|0,00|0,00|9,00|0,00|0,00|0,00|0,00|9,00|0,00|9,00|0,00|0,00|") {
			t.Fatalf("E110 incorreto:\n%s", b)
		}
	}
	if _, err := Gerar(escrituracaoTeste(2028)); err == nil {
		t.Fatal("2028 sem leiaute")
	}
}

// X-58: E116 com o adicional do FECEP (COD_OR 006, DAE 2036 na Bahia) e o Simples Nacional fora da EFD.
func TestGerarE116FECEPESimples(t *testing.T) {
	for _, ano := range []int{2026, 2027} {
		e := escrituracaoTeste(ano)
		e.Obrigacoes = []Obrigacao{{CodOR: CodORFECEP, CodReceita: "2036", Valor: dd("2"), Vencimento: time.Date(ano, 4, 9, 0, 0, 0, 0, time.UTC), Complemento: "FECEP 2% (Lei 7.014/96, art. 16-A)"}}
		b, err := Gerar(e)
		if err != nil {
			t.Fatal(err)
		}
		linha := fmt.Sprintf("|E116|006|2,00|0904%d|2036||||FECEP 2%% (Lei 7.014/96, art. 16-A)|03%d|", ano, ano)
		if !strings.Contains(string(b), linha) {
			t.Fatalf("E116 ausente ou diferente (%s):\n%s", linha, b)
		}
		for _, l := range strings.Split(string(b), "\r\n") {
			if strings.HasPrefix(l, "|E116|") {
				v, _ := Versao(e.Inicio)
				if err := ValidarLinha(v, l); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	e := escrituracaoTeste(2026)
	e.Empresa.CRT = 1
	if _, err := Gerar(e); err != ErrSimplesSemEFD {
		t.Fatalf("Simples não gera EFD: %v", err)
	}
}
