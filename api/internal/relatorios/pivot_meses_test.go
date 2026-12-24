package relatorios

import (
	"fmt"
	"testing"

	"github.com/shopspring/decimal"
)

// ROB-126: o pivô mostra no máximo 60 meses como coluna, mas o Total soma todos; o motor diz quantos ficaram de fora.

// pivotDeMeses monta um pivô de n meses (a partir de 2020-01), uma linha por mês, valor = índice do mês + 1.
func pivotDeMeses(n int, agrupar []string) (saidaMotor, decimal.Decimal) {
	var linhas []map[string]string
	soma := decimal.Zero
	for i := 0; i < n; i++ {
		ano, mes := 2020+i/12, i%12+1
		linhas = append(linhas, map[string]string{"data": fmt.Sprintf("%d-%02d-15", ano, mes), "valor": fmt.Sprint(i + 1), "loja": "Matriz"})
		soma = soma.Add(decimal.NewFromInt(int64(i + 1)))
	}
	e := entradaMotor{
		def: DefPersonalizado{Agrupar: agrupar, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor"}},
		fonte: []RelatorioColuna{
			{ID: "loja", Titulo: "Loja", Tipo: TipoTexto},
			{ID: "data", Titulo: "Data", Tipo: TipoData},
			{ID: "valor", Titulo: "Valor", Tipo: TipoNumero},
		},
		linhas: linhas,
	}
	return e.executar(), soma
}

func TestPivotMeses_AcimaDe60OmiteOsMaisAntigosEOTotalSomaTodos(t *testing.T) {
	for nome, agrupar := range map[string][]string{"agrupado": {"loja"}, "sem agrupamento": nil} {
		t.Run(nome, func(t *testing.T) {
			out, soma := pivotDeMeses(62, agrupar)
			if out.mesesOmitidos != 2 {
				t.Fatalf("mesesOmitidos = %d, queria 2", out.mesesOmitidos)
			}
			base := max(len(agrupar), 1) // sem agrupamento há a coluna «medida»
			if got := len(out.colunas) - base - 1; got != 60 {
				t.Fatalf("colunas de mês = %d, queria 60", got)
			}
			if out.colunas[base].ID != "m_2020-03" {
				t.Errorf("primeira coluna de mês = %s, queria m_2020-03 (os 2 mais antigos saem)", out.colunas[base].ID)
			}
			if len(out.linhas) != 1 {
				t.Fatalf("linhas = %d, queria 1", len(out.linhas))
			}
			linha := out.linhas[0]
			if out.colunas[len(out.colunas)-1].ID != "total" {
				t.Fatalf("a última coluna devia ser o Total")
			}
			total, ok := lerNumero(linha[len(linha)-1])
			if !ok || !total.Equal(soma) {
				t.Errorf("Total = %q, queria a soma dos 62 meses (%s)", linha[len(linha)-1], soma)
			}
			// as colunas mostradas somam menos que o Total: é isso que a tela avisa
			vista := decimal.Zero
			for _, c := range linha[base : len(linha)-1] {
				v, _ := lerNumero(c)
				vista = vista.Add(v)
			}
			if !vista.Equal(soma.Sub(decimal.NewFromInt(3))) { // meses omitidos valem 1 e 2
				t.Errorf("soma das colunas = %s, queria %s", vista, soma.Sub(decimal.NewFromInt(3)))
			}
		})
	}
}

func TestPivotMeses_Exatos60NaoOmitemNada(t *testing.T) {
	for nome, agrupar := range map[string][]string{"agrupado": {"loja"}, "sem agrupamento": nil} {
		t.Run(nome, func(t *testing.T) {
			out, soma := pivotDeMeses(60, agrupar)
			if out.mesesOmitidos != 0 {
				t.Fatalf("mesesOmitidos = %d, queria 0", out.mesesOmitidos)
			}
			base := max(len(agrupar), 1)
			if got := len(out.colunas) - base - 1; got != 60 {
				t.Fatalf("colunas de mês = %d, queria 60", got)
			}
			linha := out.linhas[0]
			if total, ok := lerNumero(linha[len(linha)-1]); !ok || !total.Equal(soma) {
				t.Errorf("Total = %q, queria %s", linha[len(linha)-1], soma)
			}
		})
	}
}
