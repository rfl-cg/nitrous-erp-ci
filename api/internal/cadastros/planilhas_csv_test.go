package cadastros

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/planilha"
)

// O encoding/csv monta registros lógicos: o "\n" dentro de aspas não fecha o registro. A checagem de tamanho tem de seguir as
// aspas (e não as linhas físicas), senão linhas curtas com campos entre aspas e quebra viram UM registro de milhões de campos.
func TestCSVRegistroLogicoGiganteComQuebraEntreAspasEhRecusado(t *testing.T) {
	const alvo = 14 << 20
	ataques := map[string]string{}
	// linhas físicas de ~60 KB de ";" separadas por campos entre aspas com quebra de linha: nenhuma linha passa de 64 KB
	var a strings.Builder
	a.WriteString("Nome;Valor\n")
	unidade := strings.Repeat(";", 60000) + "\"x\nx\""
	for a.Len() < alvo {
		a.WriteString(unidade)
	}
	a.WriteString("\n")
	ataques["linhas de 60 KB + aspas com quebra"] = a.String()
	// milhões de campos curtos entre aspas, cada um com quebra de linha
	var b strings.Builder
	b.WriteString("Nome;Valor\n")
	for b.Len() < alvo {
		b.WriteString("\"x\nx\";")
	}
	b.WriteString("\n")
	ataques["campos curtos entre aspas com quebra"] = b.String()
	// aspa escapada e aspa literal no caminho
	var c strings.Builder
	c.WriteString("Nome;Valor\n")
	for c.Len() < alvo {
		c.WriteString("\"a\"\"b\nc\";TV 50\" LED;")
	}
	c.WriteString("\n")
	ataques["aspa escapada e literal"] = c.String()
	// um campo entre aspas que nunca fecha (o csv.Reader com LazyQuotes leria até o fim do arquivo)
	ataques["aspa que nunca fecha"] = "Nome;Valor\n\"" + strings.Repeat("a\n", alvo/2)

	for nome, conteudo := range ataques {
		var antes, depois runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&antes)
		t0 := time.Now()
		_, err := LerPlanilhaAte("ataque.csv", []byte(conteudo), 10000)
		dur := time.Since(t0)
		runtime.ReadMemStats(&depois)
		alocado := depois.TotalAlloc - antes.TotalAlloc
		if err == nil || !strings.Contains(err.Error(), "64 KB") {
			t.Errorf("%s: esperava recusa por registro longo, veio %v", nome, err)
		}
		if limite := uint64(6*len(conteudo)) + 32<<20; alocado > limite {
			t.Errorf("%s: %d MB alocados (limite %d MB)", nome, alocado>>20, limite>>20)
		}
		if dur > 3*time.Second {
			t.Errorf("%s: a recusa levou %v", nome, dur)
		}
		t.Logf("%s: recusado em %v, %d MB alocados para %d MB de arquivo", nome, dur.Round(time.Millisecond), alocado>>20, len(conteudo)>>20)
	}
}

// Arquivo legítimo: observação de várias linhas entre aspas, aspa escapada, vírgula/ponto e vírgula dentro de aspas e uma aspa
// literal no meio do campo ("TV 50" LED"), que não pode fazer o resto do arquivo parecer estar dentro de aspas.
func TestCSVLegitimoComAspasQuebrasEPolegadas(t *testing.T) {
	csv := "Nome;Observação;Preço\r\n" +
		"\"TV 50\"\" LED\";\"linha 1\nlinha 2\nlinha 3\";\"1.999,90\"\r\n" +
		"TV 50\" LED;obs simples;100\n" +
		"\"Cabo \"\"especial\"\"\";\"a;b\";5\n" +
		"Monitor 27\";\"duas\nlinhas\";200\n"
	rows, err := LerPlanilhaAte("legitimo.csv", []byte(csv), 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 {
		t.Fatalf("%d linhas: %q", len(rows), rows)
	}
	quer := [][]string{
		{"Nome", "Observação", "Preço"},
		{"TV 50\" LED", "linha 1\nlinha 2\nlinha 3", "1.999,90"},
		{"TV 50\" LED", "obs simples", "100"},
		{"Cabo \"especial\"", "a;b", "5"},
		{"Monitor 27\"", "duas\nlinhas", "200"},
	}
	for i := range quer {
		if fmt.Sprint(rows[i]) != fmt.Sprint(quer[i]) {
			t.Errorf("linha %d: %q, esperava %q", i, rows[i], quer[i])
		}
	}
	// muitos registros legítimos de várias linhas
	var b strings.Builder
	b.WriteString("Nome,Observação\n")
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&b, "Item %d,\"primeira linha\nsegunda linha, com vírgula\nterceira \"\"entre aspas\"\"\"\n", i)
	}
	if rows, err := LerPlanilhaAte("muitos.csv", []byte(b.String()), 10000); err != nil || len(rows) != 3001 {
		t.Fatalf("%d linhas, %v", len(rows), err)
	}
}

// As linhas com colunas vazias sobrando no fim (Excel) continuam passando.
func TestCSVComSeparadoresSobrandoNoFim(t *testing.T) {
	csv := "Nome;Valor" + strings.Repeat(";", 500) + "\nItem;1" + strings.Repeat(";", 500) + "\n"
	rows, err := LerPlanilhaAte("sobra.csv", []byte(csv), 100)
	if err != nil || len(rows) != 2 || len(rows[0]) != 2 {
		t.Fatalf("%v %q", err, rows)
	}
}

// DUP-77: o CSV que o sistema exporta (planilha.ToCSV, com «'» nas fórmulas) volta igual na importação. O valor com espaço na
// frente volta sem ele, como qualquer célula importada (lerPlanilha corta os espaços).
func TestLerPlanilhaDesfazOApostrofoDaExportacao(t *testing.T) {
	cels := []string{"=1+1", " =1+1", "+55 (75) 99104-9960", "-12,50", "@SOMA(1)", "Pão \"Bom\"", "'abc"}
	b, err := planilha.ToCSV([]string{"Nome", "A", "B", "C", "D", "E", "F"}, [][]string{cels})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "' =1+1") || !strings.Contains(string(b), ";+55 (75) 99104-9960;") {
		t.Fatalf("exportação: %q", b)
	}
	rows, err := lerPlanilha("x.csv", b, 10)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range cels {
		if rows[1][i] != strings.TrimSpace(c) {
			t.Errorf("coluna %d: %q, quer %q", i, rows[1][i], strings.TrimSpace(c))
		}
	}
}
