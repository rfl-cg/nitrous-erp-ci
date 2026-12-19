package relatorios

import (
	"slices"
	"testing"
)

// TEST-119: auxiliares dos testes do motor do relatório personalizado (R-14). O motor não lê o banco: basta montar a
// `entradaMotor` à mão, com a fonte, a receita e as linhas que a fonte já entregou. Todos os testes de
// `personalizados_*_test.go` usam estas três funções (regra 8: uma só maneira de montar a entrada).

// fonteMotor é a fonte de exemplo dos testes: data, loja (texto), valor, custo (dinheiro) e qtd (número).
func fonteMotor() []RelatorioColuna {
	return colunasDe([]colunaDef{
		{"data", "Data", TipoData, "data", true, false},
		{"loja", "Loja", TipoTexto, "lower(loja)", true, false},
		{"valor", "Valor", TipoDinheiro, "valor", true, false},
		{"custo", "Custo", TipoDinheiro, "custo", false, true},
		{"qtd", "Quantidade", TipoNumero, "qtd", false, false},
	})
}

// linhaMotor monta uma linha da fonte: data, loja, valor e custo (o que não importa ao teste vai vazio).
func linhaMotor(data, loja, valor, custo string) map[string]string {
	return map[string]string{"data": data, "loja": loja, "valor": valor, "custo": custo}
}

// motorDe monta a entrada do motor com as fórmulas já lidas (uma expressão inválida derruba o teste, não o motor).
func motorDe(t *testing.T, def DefPersonalizado, linhas []map[string]string, formulas ...FormulaPersonalizada) *entradaMotor {
	t.Helper()
	e := &entradaMotor{def: def, fonte: fonteMotor(), linhas: linhas}
	for _, fm := range formulas {
		f, err := LerFormula(fm.Expressao)
		if err != nil {
			t.Fatalf("fórmula %s (%q): %v", fm.ID, fm.Expressao, err)
		}
		e.formulas = append(e.formulas, formulaPronta{def: fm, f: f})
	}
	e.def.Formulas = formulas
	return e
}

// idsColunas devolve os ids das colunas do resultado, para conferir a ordem.
func idsColunas(cols []ColunaPersonalizada) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.ID
	}
	return out
}

func igualTextos(a, b []string) bool { return slices.Equal(a, b) }
