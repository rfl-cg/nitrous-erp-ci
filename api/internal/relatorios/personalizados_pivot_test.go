package relatorios

import (
	"fmt"
	"testing"
)

// TEST-119: a tabela dinâmica (`pivot`) do motor do relatório personalizado. Valores esperados calculados à mão; as datas são
// fixas nas linhas (nenhum teste olha o relógio). O corte de mais de 60 meses fica de fora: é o que o ROB-126 muda.

func pivotDe(t *testing.T, def DefPersonalizado, linhas []map[string]string, formulas ...FormulaPersonalizada) saidaMotor {
	t.Helper()
	return motorDe(t, def, linhas, formulas...).pivot()
}

func conferirLinhas(t *testing.T, nome string, got, quer [][]string) {
	t.Helper()
	if len(got) != len(quer) {
		t.Fatalf("%s: %d linhas %v, esperava %d %v", nome, len(got), got, len(quer), quer)
	}
	for i := range quer {
		if !igualTextos(got[i], quer[i]) {
			t.Errorf("%s, linha %d: %v, esperava %v", nome, i, got[i], quer[i])
		}
	}
}

func TestPivotUmMesUmGrupo(t *testing.T) {
	s := pivotDe(t, DefPersonalizado{Agrupar: []string{"loja"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor"}}, []map[string]string{
		linhaMotor("2026-03-05", "A", "100.00", ""), linhaMotor("2026-03-20", "A", "50,5", ""),
	})
	if got, quer := idsColunas(s.colunas), []string{"loja", "m_2026-03", "total"}; !igualTextos(got, quer) {
		t.Fatalf("colunas %v, esperava %v", got, quer)
	}
	if c := s.colunas[1]; c.Titulo != "mar/2026" || c.Tipo != TipoDinheiro {
		t.Errorf("coluna do mês: %+v (o tipo vem da medida)", c)
	}
	conferirLinhas(t, "um mês", s.linhas, [][]string{{"A", "150.50", "150.50"}})
	if got := s.tipos; !igualTextos(got, []string{LinhaDado}) {
		t.Errorf("tipos %v", got)
	}
}

func TestPivotTresMesesDoisGruposComTotal(t *testing.T) {
	// A: jan 100 + 20 (a hora na data não muda o mês), mar 30. B: fev 7,5, mar 2,5.
	// Total: jan 120, fev 7,5, mar 32,5, geral 160.
	linhas := []map[string]string{
		linhaMotor("2026-01-10", "A", "100", ""), linhaMotor("2026-01-31 23:59:00", "A", "20", ""), linhaMotor("2026-03-02", "A", "30", ""),
		linhaMotor("2026-02-15", "B", "7.5", ""), linhaMotor("2026-03-01T10:00:00-03:00", "B", "2.5", ""),
	}
	def := DefPersonalizado{Agrupar: []string{"loja"}, TotalGeral: true, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor"}}
	s := pivotDe(t, def, linhas)
	if got, quer := idsColunas(s.colunas), []string{"loja", "m_2026-01", "m_2026-02", "m_2026-03", "total"}; !igualTextos(got, quer) {
		t.Fatalf("colunas %v, esperava %v", got, quer)
	}
	conferirLinhas(t, "três meses", s.linhas, [][]string{
		{"A", "120.00", "", "30.00", "150.00"},
		{"B", "", "7.50", "2.50", "10.00"},
		{"Total", "120.00", "7.50", "32.50", "160.00"},
	})
	if got, quer := s.tipos, []string{LinhaDado, LinhaDado, LinhaTotal}; !igualTextos(got, quer) {
		t.Errorf("tipos %v", got)
	}
	// gráfico: o total de cada grupo, do maior para o menor
	if len(s.grafico) != 2 || s.grafico[0] != (PontoPersonalizado{"A", "150.00"}) || s.grafico[1] != (PontoPersonalizado{"B", "10.00"}) {
		t.Errorf("gráfico %+v", s.grafico)
	}
	// ordem pelo total, crescente e decrescente; pelo mês de B (A não tem fevereiro: vazio vai por último e, na decrescente, por primeiro)
	for _, c := range []struct {
		por  string
		desc bool
		quer []string
	}{
		{"total", false, []string{"B", "A"}}, {"total", true, []string{"A", "B"}},
		{"m_2026-02", false, []string{"B", "A"}}, {"m_2026-02", true, []string{"A", "B"}},
	} {
		d := def
		d.OrdenarPor, d.Desc = c.por, c.desc
		s := pivotDe(t, d, linhas)
		if got := []string{s.linhas[0][0], s.linhas[1][0]}; !igualTextos(got, c.quer) {
			t.Errorf("ordem por %s desc=%v: %v, esperava %v", c.por, c.desc, got, c.quer)
		}
		if s.tipos[2] != LinhaTotal || s.linhas[2][0] != "Total" {
			t.Errorf("o total fica sempre por último: %v", s.linhas[2])
		}
	}
}

func TestPivotVariosAnosMesesEmOrdem(t *testing.T) {
	// 24 meses, de 2025-01 a 2026-12, entregues fora de ordem: as colunas saem em ordem cronológica; cada mês vale o próprio número.
	var linhas []map[string]string
	for i := 23; i >= 0; i-- {
		ano, mes := 2025+i/12, i%12+1
		linhas = append(linhas, linhaMotor(fmt.Sprintf("%d-%02d-15", ano, mes), "A", fmt.Sprint(i+1), ""))
	}
	s := pivotDe(t, DefPersonalizado{Agrupar: []string{"loja"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor"}}, linhas)
	if len(s.colunas) != 1+24+1 {
		t.Fatalf("%d colunas, esperava 26", len(s.colunas))
	}
	if s.colunas[1].ID != "m_2025-01" || s.colunas[1].Titulo != "jan/2025" || s.colunas[12].ID != "m_2025-12" || s.colunas[13].ID != "m_2026-01" || s.colunas[24].ID != "m_2026-12" || s.colunas[24].Titulo != "dez/2026" {
		t.Errorf("colunas fora de ordem: %v", idsColunas(s.colunas))
	}
	if r := s.linhas[0]; r[1] != "1.00" || r[24] != "24.00" || r[25] != "300.00" { // 1+2+…+24 = 300
		t.Errorf("linha: %v", r)
	}
}

func TestPivotSemAgrupamentoUmaLinhaSo(t *testing.T) {
	// Sem agrupar: uma linha, rotulada com o título da medida, numa coluna «medida» de texto. TotalGeral não acrescenta linha
	// (a linha já é o total). Sem linha na fonte, o resultado é vazio.
	def := DefPersonalizado{TotalGeral: true, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor"}}
	s := pivotDe(t, def, []map[string]string{
		linhaMotor("2026-01-10", "A", "10", ""), linhaMotor("2026-02-10", "B", "5", ""), linhaMotor("2026-02-11", "C", "1", ""),
	})
	if got, quer := idsColunas(s.colunas), []string{"medida", "m_2026-01", "m_2026-02", "total"}; !igualTextos(got, quer) {
		t.Fatalf("colunas %v, esperava %v", got, quer)
	}
	if s.colunas[0].Tipo != TipoTexto || s.colunas[0].Titulo != "Valor" {
		t.Errorf("coluna da medida: %+v", s.colunas[0])
	}
	conferirLinhas(t, "sem agrupar", s.linhas, [][]string{{"Valor", "10.00", "6.00", "16.00"}})
	if s.tipos[0] != LinhaDado || len(s.tipos) != 1 {
		t.Errorf("tipos %v", s.tipos)
	}
	if s := pivotDe(t, def, nil); len(s.linhas) != 0 {
		t.Errorf("sem linhas: %v", s.linhas)
	}
}

func TestPivotAgregacoes(t *testing.T) {
	// Um grupo; janeiro com quatro linhas (10, 20, texto, vazio), fevereiro com uma (7). A coluna do mês e o Total seguem a agregação.
	linhas := []map[string]string{
		linhaMotor("2026-01-01", "A", "10", ""), linhaMotor("2026-01-02", "A", "20", ""),
		linhaMotor("2026-01-03", "A", "abc", ""), linhaMotor("2026-01-04", "A", "", ""),
		linhaMotor("2026-02-01", "A", "7", ""),
	}
	casos := []struct {
		agg  string
		quer []string // jan, fev, total
		tipo string
	}{
		{"", []string{"30.00", "7.00", "37.00"}, TipoDinheiro}, // vazio = soma
		{"soma", []string{"30.00", "7.00", "37.00"}, TipoDinheiro},
		{"media", []string{"15.00", "7.00", "12.33"}, TipoDinheiro}, // (10+20+7)/3 = 12,3333…; texto e vazio fora
		{"min", []string{"10.00", "7.00", "7.00"}, TipoDinheiro},
		{"max", []string{"20.00", "7.00", "20.00"}, TipoDinheiro},
		{"contagem", []string{"2", "1", "3"}, TipoNumero}, // só as células com valor, como no agregar (ROB-127); o tipo vira número
	}
	for _, c := range casos {
		s := pivotDe(t, DefPersonalizado{Agrupar: []string{"loja"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor", Agregacao: c.agg}}, linhas)
		conferirLinhas(t, "agregação "+c.agg, s.linhas, [][]string{{"A", c.quer[0], c.quer[1], c.quer[2]}})
		for _, col := range s.colunas[1:] {
			if col.Tipo != c.tipo {
				t.Errorf("%s: tipo de %s = %s, esperava %s", c.agg, col.ID, col.Tipo, c.tipo)
			}
		}
	}
}

func TestPivotMinMaxComUmValorSo(t *testing.T) {
	linhas := []map[string]string{linhaMotor("2026-05-05", "A", "-4.25", "")}
	for _, agg := range []string{"min", "max", "media", "soma"} {
		s := pivotDe(t, DefPersonalizado{Agrupar: []string{"loja"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor", Agregacao: agg}}, linhas)
		conferirLinhas(t, agg, s.linhas, [][]string{{"A", "-4.25", "-4.25"}})
	}
}

func TestPivotMedidaComFormula(t *testing.T) {
	// Lucro = valor − custo, linha a linha: jan 100−60 = 40 e 50−70 = −20. A fórmula de margem divide pelo custo; custo 0 não
	// tem valor e a linha sai da soma.
	linhas := []map[string]string{
		linhaMotor("2026-01-02", "A", "100", "60"), linhaMotor("2026-01-03", "A", "50", "70"), linhaMotor("2026-01-04", "A", "30", "0"),
	}
	lucro := FormulaPersonalizada{ID: "f1", Titulo: "Lucro", Expressao: "[valor]-[custo]"}
	margem := FormulaPersonalizada{ID: "f2", Titulo: "Margem", Expressao: "[f1]/[custo]*100", Tipo: "percentual"}
	s := pivotDe(t, DefPersonalizado{Pivot: &PivotPersonalizado{Data: "data", Medida: "f1"}}, linhas, lucro)
	conferirLinhas(t, "lucro", s.linhas, [][]string{{"Lucro", "50.00", "50.00"}}) // 40 − 20 + (30 − 0) = 50
	if c := s.colunas[1]; c.Tipo != TipoNumero {
		t.Errorf("fórmula sem tipo vale número: %+v", c)
	}
	// com a média de cada mês: (40 − 20 + 30)/3 = 16,67
	s = pivotDe(t, DefPersonalizado{Pivot: &PivotPersonalizado{Data: "data", Medida: "f1", Agregacao: "media"}}, linhas, lucro)
	conferirLinhas(t, "média do lucro", s.linhas, [][]string{{"Lucro", "16.67", "16.67"}})
	// margem de 40/60*100 = 66,67 e −20/70*100 = −28,57; a de custo 0 não tem valor e sai: soma 38,10
	s = pivotDe(t, DefPersonalizado{Pivot: &PivotPersonalizado{Data: "data", Medida: "f2"}}, linhas, lucro, margem)
	conferirLinhas(t, "margem", s.linhas, [][]string{{"Margem", "38.10", "38.10"}})
	if c := s.colunas[1]; c.Tipo != "percentual" || s.colunas[0].Titulo != "Margem" {
		t.Errorf("tipo e título vêm da fórmula: %+v / %+v", c, s.colunas[0])
	}
}

func TestPivotLinhaSemDataEntraNoTotalSoNoTotal(t *testing.T) {
	linhas := []map[string]string{
		linhaMotor("2026-03-10", "A", "10", ""), linhaMotor("", "A", "5", ""), linhaMotor("sem data", "A", "1", ""), linhaMotor("2026", "A", "2", ""),
	}
	s := pivotDe(t, DefPersonalizado{Agrupar: []string{"loja"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor"}}, linhas)
	conferirLinhas(t, "sem data", s.linhas, [][]string{{"A", "10.00", "18.00"}})
	// nenhuma linha com data: não há coluna de mês, só o total
	s = pivotDe(t, DefPersonalizado{Agrupar: []string{"loja"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor"}}, linhas[1:])
	if got, quer := idsColunas(s.colunas), []string{"loja", "total"}; !igualTextos(got, quer) {
		t.Fatalf("colunas %v, esperava %v", got, quer)
	}
	conferirLinhas(t, "só sem data", s.linhas, [][]string{{"A", "8.00"}})
}

func TestPivotGrupoVazioEMedidaSemNumero(t *testing.T) {
	// Loja vazia vira o grupo «(sem valor)» (e vem depois de «A» só por ordem de texto: «(» antes de «A»); um grupo cuja medida
	// nunca tem número fica com as células e o total vazios, não zerados.
	linhas := []map[string]string{
		linhaMotor("2026-01-01", "A", "10", ""), linhaMotor("2026-01-02", "", "4", ""), linhaMotor("2026-01-03", "  ", "1", ""),
		linhaMotor("2026-01-04", "C", "", ""), linhaMotor("2026-01-05", "C", "x", ""),
	}
	s := pivotDe(t, DefPersonalizado{Agrupar: []string{"loja"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor"}}, linhas)
	conferirLinhas(t, "grupos", s.linhas, [][]string{
		{"(sem valor)", "5.00", "5.00"}, {"A", "10.00", "10.00"}, {"C", "", ""},
	})
}

func TestPivotDoisCamposDeAgrupamento(t *testing.T) {
	linhas := []map[string]string{
		linhaMotor("2026-01-01", "A", "1", ""), linhaMotor("2026-01-02", "A", "2", ""), linhaMotor("2026-02-03", "B", "3", ""),
	}
	linhas[0]["qtd"], linhas[1]["qtd"], linhas[2]["qtd"] = "x", "y", "x"
	s := pivotDe(t, DefPersonalizado{Agrupar: []string{"loja", "qtd"}, TotalGeral: true, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor"}}, linhas)
	if got, quer := idsColunas(s.colunas), []string{"loja", "qtd", "m_2026-01", "m_2026-02", "total"}; !igualTextos(got, quer) {
		t.Fatalf("colunas %v, esperava %v", got, quer)
	}
	conferirLinhas(t, "dois campos", s.linhas, [][]string{
		{"A", "x", "1.00", "", "1.00"}, {"A", "y", "2.00", "", "2.00"}, {"B", "x", "", "3.00", "3.00"}, {"Total", "", "3.00", "3.00", "6.00"},
	})
}

// ROB-153: com os meses como colunas, «João» e «Joao» também saem cada um junto, sem se intercalar pelo 2º campo, mesmo
// quando a coluna pedida na ordenação empata os dois.
func TestPivotNomesQueSoDiferemNoAcentoNaoSeIntercalam(t *testing.T) {
	linhas := []map[string]string{
		linhaMotor("2026-01-01", "João", "1", ""), linhaMotor("2026-01-02", "Joao", "2", ""), linhaMotor("2026-01-03", "João", "3", ""),
	}
	linhas[0]["qtd"], linhas[1]["qtd"], linhas[2]["qtd"] = "1", "2", "3"
	for _, ordenar := range []string{"", "loja"} {
		s := pivotDe(t, DefPersonalizado{Agrupar: []string{"loja", "qtd"}, OrdenarPor: ordenar, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor"}}, linhas)
		conferirLinhas(t, "ordenar por "+ordenar, s.linhas, [][]string{
			{"Joao", "2", "2.00", "2.00"}, {"João", "1", "1.00", "1.00"}, {"João", "3", "3.00", "3.00"},
		})
	}
}

func TestRotuloMesEMesDe(t *testing.T) {
	for _, c := range []struct{ ym, quer string }{
		{"2026-01", "jan/2026"}, {"2026-12", "dez/2026"}, {"2026-00", "2026-00"}, {"2026-13", "2026-13"}, {"2026-1", "2026-1"}, {"", ""}, {"2026-ab", "2026-ab"},
	} {
		if got := rotuloMes(c.ym); got != c.quer {
			t.Errorf("rotuloMes(%q) = %q, esperava %q", c.ym, got, c.quer)
		}
	}
	for _, c := range []struct{ v, quer string }{
		{"2026-03-05", "2026-03"}, {" 2026-03-05 ", "2026-03"}, {"2026-03", "2026-03"}, {"2026-3", ""}, {"20260305", ""}, {"", ""}, {"05/03/2026", ""},
	} {
		if got := mesDe(c.v); got != c.quer {
			t.Errorf("mesDe(%q) = %q, esperava %q", c.v, got, c.quer)
		}
	}
}
