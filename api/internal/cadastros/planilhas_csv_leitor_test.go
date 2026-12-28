package cadastros

import (
	"reflect"
	"testing"

	"nitrous/api/internal/platform/texto"
)

// DUP-18: lerPlanilha passou a usar o leitor comum (planilha.LerCSV). Cada entrada tem o resultado que o leitor antigo dava
// (a tabela rodou nos dois): a troca não muda nada para quem importa, nem as mensagens do assistente.
func TestLerPlanilhaCSVResultadoIdenticoAoLeitorAntigo(t *testing.T) {
	cabo := [][]string{{"Nome", "Preço"}, {"Cabo", "10,5"}}
	for _, c := range []struct {
		nome string
		csv  string
		rows [][]string
		erro string
	}{
		{"ponto e vírgula com BOM", texto.BOM + "Nome;Preço\nCabo;10,5\n", cabo, ""},
		{"vírgula", "Nome,Preço\nCabo,10,5\n", [][]string{{"Nome", "Preço"}, {"Cabo", "10", "5"}}, ""},
		{"latin1 (Windows-1252)", "Nome;Descri\xe7\xe3o\nA;\x93B\x94\n", [][]string{{"Nome", "Descrição"}, {"A", "“B”"}}, ""},
		{"aspas, aspa escapada, polegada e quebra", "Nome;Obs\n\"TV 50\"\" LED\";\"l1\nl2\"\nTV 50\" LED;x\n", [][]string{{"Nome", "Obs"}, {"TV 50\" LED", "l1\nl2"}, {"TV 50\" LED", "x"}}, ""},
		{"CRLF, linha em branco e colunas vazias no fim", "Nome;Preço;;\r\n\r\nCabo;10,5;;\r\n;;;\r\n", cabo, ""},
		{"empate de ; e , na 1ª linha vale a vírgula", "a;b,c\n1;2,3\n", [][]string{{"a;b", "c"}, {"1;2", "3"}}, ""},
		{"tabulação não é separador aqui", "a\tb\n1\t2\n", [][]string{{"a\tb"}, {"1\t2"}}, ""},
		{"binário", "Nome;Preço\x00\nA;1\n", nil, "O arquivo não é um CSV de texto. Envie um arquivo .xlsx ou .csv."},
		{"só o cabeçalho", "Nome;Preço\n", nil, "A planilha precisa ter uma linha de cabeçalho e pelo menos uma linha de dados."},
		{"vazio", "", nil, "A planilha precisa ter uma linha de cabeçalho e pelo menos uma linha de dados."},
	} {
		t.Run(c.nome, func(t *testing.T) {
			rows, err := LerPlanilha("itens.csv", []byte(c.csv))
			if c.erro != "" {
				if err == nil || err.Error() != c.erro {
					t.Fatalf("erro = %v; quero %q", err, c.erro)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(rows, c.rows) {
				t.Fatalf("rows = %q (%v); quero %q", rows, err, c.rows)
			}
		})
	}
}
