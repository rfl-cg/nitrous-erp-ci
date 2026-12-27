package contabilidade

import (
	"reflect"
	"strings"
	"testing"

	"nitrous/api/internal/platform/planilha"
)

// DUP-18: lerCSV passou a usar o leitor comum (planilha.LerCSV). Cada entrada tem o resultado que o leitor antigo dava.
func TestLerCSVResultadoIdenticoAoLeitorAntigo(t *testing.T) {
	cx := [][]string{{"codigo", "nome"}, {"1.1.01", "Caixa"}}
	for _, c := range []struct {
		nome, csv string
		quero     [][]string
	}{
		{"ponto e vírgula com BOM", "\xef\xbb\xbfcodigo;nome\n1.1.01;Caixa\n", cx},
		{"vírgula", "codigo,nome\n1.1.01,Caixa\n", cx},
		{"tabulação", "codigo\tnome\n1.1.01\tCaixa\n", cx},
		{"CRLF sem a última quebra", "codigo;nome\r\n1.1.01;Caixa", cx},
		{"ponto e vírgula vence a tabulação", "codigo;nome\t\n1.1.01;Caixa\t\n", [][]string{{"codigo", "nome\t"}, {"1.1.01", "Caixa\t"}}},
		{"uma coluna só: ponto e vírgula por padrão", "codigo\n1.1.01;x\n", [][]string{{"codigo"}, {"1.1.01", "x"}}},
		{"aspas e linhas de larguras diferentes", "a;b;c\n\"x;1\";\"y\"\"z\"\nsó\n", [][]string{{"a", "b", "c"}, {"x;1", "y\"z"}, {"só"}}},
		{"aspa solta (LazyQuotes)", "a;b\nTV 50\" LED;1\n", [][]string{{"a", "b"}, {"TV 50\" LED", "1"}}},
		{"ponto e vírgula vence a maioria de vírgulas", "a,b;c\n1,2;3\n", [][]string{{"a,b", "c"}, {"1,2", "3"}}},
		{"cabeçalho com vírgulas e um ponto e vírgula", "Conta, código completo, nome;Tipo\nx;y\n", [][]string{{"Conta, código completo, nome", "Tipo"}, {"x", "y"}}},
		{"vazio", "", nil},
	} {
		t.Run(c.nome, func(t *testing.T) {
			got, err := lerCSV(c.csv)
			if err != nil || !reflect.DeepEqual(got, c.quero) {
				t.Fatalf("got %q (%v); quero %q", got, err, c.quero)
			}
		})
	}
}

// O CSV exportado pelo de-para volta igual na importação (lerCSV + DesfazerSeguroCSV, como em ImportarDePara), inclusive com
// células que o SeguroTexto protege (fórmula), aspas, ponto e vírgula e quebra de linha dentro do texto.
func TestCSVDeParaIdaEVoltaIgual(t *testing.T) {
	d := ContabDePara{
		Contas: []ContabDeParaLinha{
			{Origem: "plano_conta", Codigo: "2.1.01", Nome: "Aluguel; \"sede\"\nmatriz", CodCta: "4.1.02", NomeCta: "Despesa com aluguel"},
			{Origem: "conta_bancaria", Codigo: "-1", Nome: "=HYPERLINK(\"http://x\")", CodCta: "+9", NomeCta: "@a"},
			{Origem: "plano_conta", Codigo: "\tx", Nome: "'já tem apóstrofo", CodCta: "", NomeCta: ""},
		},
		Apoio: []ContabApoioLinha{{Chave: "clientes", Nome: "Clientes (a receber)", CodCta: "-2", NomeCta: "=2"}},
	}
	l, err := lerCSV(string(montarCSVDePara(d)))
	if err != nil {
		t.Fatal(err)
	}
	col := func(r []string, i int) string { return planilha.DesfazerSeguroCSV(strings.TrimSpace(r[i])) }
	var quero [][]string
	for _, c := range d.Contas {
		quero = append(quero, []string{c.Origem, c.Codigo, c.Nome, c.CodCta, c.NomeCta})
	}
	for _, a := range d.Apoio {
		quero = append(quero, []string{"apoio", a.Chave, a.Nome, a.CodCta, a.NomeCta})
	}
	if len(l) != len(quero)+1 {
		t.Fatalf("linhas lidas: %d", len(l))
	}
	for i, r := range l[1:] {
		got := make([]string, 5)
		for j := range got {
			got[j] = col(r, j)
		}
		// o Nome do apoio e o da origem vão sem proteção, e o TrimSpace da importação tira o \t do começo de "\tx" depois do desfazer
		want := append([]string(nil), quero[i]...)
		for j := range want {
			want[j] = strings.TrimSpace(want[j])
		}
		for j := range got {
			if strings.TrimSpace(got[j]) != want[j] {
				t.Errorf("linha %d coluna %d: got %q; quero %q", i+1, j, got[j], want[j])
			}
		}
	}
}
