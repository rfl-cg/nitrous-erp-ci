package cadastros

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/texto"
)

func FuzzLerPlanilha(f *testing.F) {
	// Casos de aspas, quebras e números das suítes CSV e XLSX.
	f.Add(false, false, []byte(texto.BOM+"Nome;Observação;Preço\r\n\"TV 50\"\" LED\";\"linha 1\nlinha 2\";1.999,90\r\n"))
	f.Add(false, false, []byte("Nome,Preço\nCabo,10.125\n"))
	celula := `<c r="A2" t="inlineStr"><is><t>Item</t></is></c><c r="B2"><v>10.125</v></c>`
	planilha := func(t testing.TB, linha []byte) []byte {
		return xlsxMinimo(t, 2, func(i int) string {
			if i == 1 {
				return `<c r="A1" t="inlineStr"><is><t>Nome</t></is></c><c r="B1" t="inlineStr"><is><t>Custo</t></is></c>`
			}
			return string(linha)
		})
	}
	f.Add(true, false, planilha(f, []byte(celula)))
	f.Add(true, true, []byte(celula))
	f.Add(true, false, []byte("PK"))
	f.Fuzz(func(t *testing.T, xlsx, celulas bool, data []byte) {
		if len(data) > 64<<10 {
			return
		}
		nome := "itens.csv"
		if xlsx {
			nome = "itens.xlsx"
			// Recompacta células mutadas para exercitar o XML interno com um ZIP íntegro.
			if celulas {
				data = planilha(t, data)
			}
		}
		rows, err := LerPlanilha(nome, data)
		if err != nil {
			return
		}
		if len(rows) < 2 || len(rows) > 5001 {
			t.Fatalf("quantidade de linhas fora do limite: %d", len(rows))
		}
		for i, row := range rows {
			if len(row) == 0 || len(row) > maxColunas || row[len(row)-1] == "" {
				t.Fatalf("largura inválida na linha %d", i)
			}
			for j, c := range row {
				if c != strings.TrimSpace(c) {
					t.Fatalf("célula %d/%d não foi aparada", i, j)
				}
			}
		}
	})
}
