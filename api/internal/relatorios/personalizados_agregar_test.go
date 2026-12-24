package relatorios

import (
	"testing"
)

// TEST-119: `agregar` (resumo de um conjunto de linhas), `ordenarPlano` e `plano` do motor do relatório personalizado.
// Valores esperados calculados à mão; sem relógio e sem banco. O `acumulador` em si já tem teste em contas_puras_test.go
// (TEST-113); aqui ele é testado pela porta de entrada, `agregar`, com o que a fonte realmente entrega (texto, vazio, «12%»).

func lerAgregado(t *testing.T, r linhaCalculada, id string) (string, bool) {
	t.Helper()
	if !r.tem[id] {
		return "", false
	}
	return r.vals[id].String(), true
}

func TestAgregarLeOQueAFonteEntrega(t *testing.T) {
	// «1.234,56» (milhar brasileiro), «12%» (o sinal cai), «-10» (negativo) valem; vazio e texto não.
	// n = 3 números: soma 1234,56 + 12 − 10 = 1236,56; média 1236,56 / 3 = 412,18666667 (8 casas); contagem 3; min −10; max 1234,56.
	linhas := []map[string]string{
		{"valor": "1.234,56"}, {"valor": "12%"}, {"valor": "-10"}, {"valor": ""}, {"valor": "abc"},
	}
	casos := []struct {
		agg, quer string
	}{
		{"", "1236.56"}, // sem agregação na receita: soma
		{"soma", "1236.56"},
		{"media", "412.18666667"},
		{"contagem", "3"}, // só as células numéricas (as 5 linhas não contam; veja TestContagemMesmoCriterioNoAgregarENoPivo)
		{"min", "-10"},
		{"max", "1234.56"},
	}
	for _, c := range casos {
		e := motorDe(t, DefPersonalizado{Agregacoes: map[string]string{"valor": c.agg}}, nil)
		r := e.agregar(linhas, []string{"valor"})
		got, ok := lerAgregado(t, r, "valor")
		if !ok || got != c.quer {
			t.Errorf("%q: %q (ok=%v), esperava %s", c.agg, got, ok, c.quer)
		}
		if q, _ := lerAgregado(t, r, "qtd_linhas"); q != "5" {
			t.Errorf("%q: qtd_linhas = %s, esperava 5 (conta todas as linhas, números ou não)", c.agg, q)
		}
	}
}

func TestAgregarSemNenhumNumero(t *testing.T) {
	// Só vazio e texto: soma e contagem valem zero; média, mínimo e máximo ficam «sem valor».
	linhas := []map[string]string{{"valor": ""}, {"valor": "abc"}, {"valor": "  "}}
	casos := []struct {
		agg, quer string
		querOk    bool
	}{
		{"soma", "0", true}, {"contagem", "0", true}, {"media", "", false}, {"min", "", false}, {"max", "", false},
	}
	for _, c := range casos {
		e := motorDe(t, DefPersonalizado{Agregacoes: map[string]string{"valor": c.agg}}, nil)
		got, ok := lerAgregado(t, e.agregar(linhas, []string{"valor"}), "valor")
		if ok != c.querOk || got != c.quer {
			t.Errorf("%s: %q ok=%v, esperava %q ok=%v", c.agg, got, ok, c.quer, c.querOk)
		}
	}
	// sem linha nenhuma: a coluna da soma vale 0 e qtd_linhas vale 0
	r := motorDe(t, DefPersonalizado{}, nil).agregar(nil, []string{"valor"})
	if v, ok := lerAgregado(t, r, "valor"); !ok || v != "0" {
		t.Errorf("soma de nada: %q ok=%v", v, ok)
	}
	if q, _ := lerAgregado(t, r, "qtd_linhas"); q != "0" {
		t.Errorf("qtd_linhas de nada: %s", q)
	}
}

func TestAgregarUmValorSoEGrande(t *testing.T) {
	// Um valor só: média, min e max são ele mesmo (inclusive negativo). Número grande não perde casa (decimal, sem float).
	for _, agg := range []string{"media", "min", "max", "soma"} {
		e := motorDe(t, DefPersonalizado{Agregacoes: map[string]string{"valor": agg}}, nil)
		if v, ok := lerAgregado(t, e.agregar([]map[string]string{{"valor": "-7,25"}}, []string{"valor"}), "valor"); !ok || v != "-7.25" {
			t.Errorf("%s com um valor: %q ok=%v", agg, v, ok)
		}
	}
	grande := []map[string]string{{"valor": "99999999999999999999"}, {"valor": "1"}}
	if v, _ := lerAgregado(t, motorDe(t, DefPersonalizado{}, nil).agregar(grande, []string{"valor"}), "valor"); v != "100000000000000000000" {
		t.Errorf("soma grande: %q", v)
	}
}

func TestAgregarAplicaFormulaSobreOsAgregados(t *testing.T) {
	// A fórmula usa os números já agregados (soma) e qtd_linhas: ([valor]-[custo]) = 150 − 140 = 10; /[qtd_linhas] = 10/3 → 3,33.
	linhas := []map[string]string{
		linhaMotor("", "A", "100", "60"), linhaMotor("", "A", "50", "80"), linhaMotor("", "A", "", ""),
	}
	e := motorDe(t, DefPersonalizado{}, nil,
		FormulaPersonalizada{ID: "f1", Titulo: "Lucro", Expressao: "[valor]-[custo]"},
		FormulaPersonalizada{ID: "f2", Titulo: "Por linha", Expressao: "[f1]/[qtd_linhas]"},
		FormulaPersonalizada{ID: "f3", Titulo: "Margem", Expressao: "[f1]/[custo_media]"}) // coluna que não existe: sem valor
	r := e.agregar(linhas, []string{"valor", "custo"})
	if v, ok := lerAgregado(t, r, "f1"); !ok || v != "10" {
		t.Errorf("f1 = %q ok=%v, esperava 10", v, ok)
	}
	if v, ok := lerAgregado(t, r, "f2"); !ok || v != "3.33" {
		t.Errorf("f2 = %q ok=%v, esperava 3.33", v, ok)
	}
	if _, ok := lerAgregado(t, r, "f3"); ok {
		t.Errorf("f3 devia ficar sem valor (referência sem número)")
	}
	// média sem número nenhum: a fórmula que a usa fica sem valor, não vira zero
	e = motorDe(t, DefPersonalizado{Agregacoes: map[string]string{"valor": "media"}}, nil, FormulaPersonalizada{ID: "f1", Titulo: "X", Expressao: "[valor]*2"})
	if _, ok := lerAgregado(t, e.agregar([]map[string]string{{"valor": ""}}, []string{"valor"}), "f1"); ok {
		t.Errorf("fórmula sobre média sem valor devia ficar sem valor")
	}
}

// ordenarPlano

func saidaOrdenar(vals ...[2]string) saidaMotor {
	s := saidaMotor{colunas: []ColunaPersonalizada{{ID: "nome", Titulo: "Nome", Tipo: TipoTexto}, {ID: "valor", Titulo: "Valor", Tipo: TipoDinheiro}}}
	for _, v := range vals {
		s.linhas = append(s.linhas, []string{v[0], v[1]})
		s.tipos = append(s.tipos, LinhaDado)
	}
	return s
}

func nomesOrdenados(s saidaMotor) []string {
	out := make([]string, len(s.linhas))
	for i, l := range s.linhas {
		out[i] = l[0]
	}
	return out
}

func TestOrdenarPlano(t *testing.T) {
	base := [][2]string{{"a", "10.00"}, {"b", "9.50"}, {"c", "10.00"}, {"d", ""}, {"e", "1.234,56"}, {"f", "-3.00"}}
	casos := []struct {
		nome, por string
		desc      bool
		quer      []string
	}{
		// números por valor, não por texto («9.50» antes de «10.00»); empate (a e c) mantém a ordem de entrada;
		// o vazio vai por último na ordem crescente e, como a ordem só se inverte, por primeiro na decrescente
		{"valor crescente", "valor", false, []string{"f", "b", "a", "c", "e", "d"}},
		{"valor decrescente", "valor", true, []string{"d", "e", "a", "c", "b", "f"}},
		// texto sem acento nem caixa; empate não existe aqui
		{"nome crescente", "nome", false, []string{"a", "b", "c", "d", "e", "f"}},
		{"nome decrescente", "nome", true, []string{"f", "e", "d", "c", "b", "a"}},
		// a entrada já está em ordem de nome: com «desc» ligado, quem ordenasse por padrão inverteria o resultado
		{"sem coluna de ordem", "", true, []string{"a", "b", "c", "d", "e", "f"}},
		{"coluna que não existe", "nada", true, []string{"a", "b", "c", "d", "e", "f"}},
	}
	for _, c := range casos {
		s := saidaOrdenar(base...)
		e := motorDe(t, DefPersonalizado{OrdenarPor: c.por, Desc: c.desc}, nil)
		e.ordenarPlano(&s)
		if got := nomesOrdenados(s); !igualTextos(got, c.quer) {
			t.Errorf("%s: %v, esperava %v", c.nome, got, c.quer)
		}
		if len(s.tipos) != len(s.linhas) {
			t.Errorf("%s: tipos e linhas desalinhados", c.nome)
		}
	}
}

func TestOrdenarPlanoTextoSemAcentoNemCaixa(t *testing.T) {
	s := saidaOrdenar([2]string{"Zé", "1"}, [2]string{"Álvaro", "2"}, [2]string{"alice", "3"}, [2]string{"Beto", "4"})
	motorDe(t, DefPersonalizado{OrdenarPor: "nome"}, nil).ordenarPlano(&s)
	if got, quer := nomesOrdenados(s), []string{"alice", "Álvaro", "Beto", "Zé"}; !igualTextos(got, quer) {
		t.Errorf("%v, esperava %v", got, quer)
	}
}

// plano: uma linha do resultado por linha da fonte, fórmulas, ordem e total geral.

func TestPlanoComFormulaOrdemETotal(t *testing.T) {
	linhas := []map[string]string{
		linhaMotor("2026-03-01", "Centro", "100.456", "60"),
		linhaMotor("2026-03-02", "Norte", "", "10"),
		linhaMotor("2026-03-03", "Sul", "50", "70"),
	}
	def := DefPersonalizado{Colunas: []string{"loja", "valor", "custo"}, OrdenarPor: "valor", Desc: true, TotalGeral: true}
	e := motorDe(t, def, linhas, FormulaPersonalizada{ID: "f1", Titulo: "Lucro", Expressao: "[valor]-[custo]", Tipo: TipoDinheiro})
	s := e.executar()
	if got, quer := idsColunas(s.colunas), []string{"loja", "valor", "custo", "f1"}; !igualTextos(got, quer) {
		t.Fatalf("colunas %v, esperava %v", got, quer)
	}
	if s.colunas[3].Tipo != TipoDinheiro || s.colunas[3].Titulo != "Lucro" {
		t.Errorf("coluna da fórmula: %+v", s.colunas[3])
	}
	// dinheiro sai com 2 casas (100,456 → 100.46); fórmula usa o número cru (100,456 − 60 = 40,456 → 40.46); sem valor, célula vazia.
	// Ordem decrescente por valor: o vazio vai primeiro (veja TestOrdenarPlano).
	quer := [][]string{
		{"Norte", "", "10.00", ""},
		{"Centro", "100.46", "60.00", "40.46"},
		{"Sul", "50.00", "70.00", "-20.00"},
		// total: soma valor 150,456 → 150.46; custo 140.00; fórmula sobre as somas: 150,456 − 140 = 10,456 → 10.46
		{"Total", "150.46", "140.00", "10.46"},
	}
	if len(s.linhas) != len(quer) {
		t.Fatalf("%d linhas, esperava %d: %v", len(s.linhas), len(quer), s.linhas)
	}
	for i, l := range quer {
		if !igualTextos(s.linhas[i], l) {
			t.Errorf("linha %d: %v, esperava %v", i, s.linhas[i], l)
		}
	}
	if got, quer := s.tipos, []string{LinhaDado, LinhaDado, LinhaDado, LinhaTotal}; !igualTextos(got, quer) {
		t.Errorf("tipos %v, esperava %v", got, quer)
	}
	// sem linhas na fonte não há linha de total
	if s := motorDe(t, def, nil).executar(); len(s.linhas) != 0 {
		t.Errorf("fonte vazia devia dar relatório vazio: %v", s.linhas)
	}
}

// ROB-127: «contagem» tem um critério só, o de `COUNT(coluna)`: conta as células com valor (texto e vazio ficam de fora).
// O relatório agrupado (`agregar`) e a tabela dinâmica (`pivot`) dão o mesmo número; para contar linhas existe a medida
// qtd_linhas. (Antes o pivô contava uma por linha: era o defeito fixado em TEST-119.)
func TestContagemMesmoCriterioNoAgregarENoPivo(t *testing.T) {
	linhas := []map[string]string{
		linhaMotor("2026-01-10", "A", "10", ""), linhaMotor("2026-01-11", "A", "", ""),
		linhaMotor("2026-01-12", "A", "abc", ""), linhaMotor("2026-01-13", "A", "5", ""),
	}
	e := motorDe(t, DefPersonalizado{Agregacoes: map[string]string{"valor": "contagem"}}, nil)
	if got, _ := lerAgregado(t, e.agregar(linhas, []string{"valor"}), "valor"); got != "2" {
		t.Errorf("agregar conta só células com valor: %s, esperava 2", got)
	}
	e = motorDe(t, DefPersonalizado{Agrupar: []string{"loja"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor", Agregacao: "contagem"}}, linhas)
	s := e.pivot()
	if len(s.linhas) != 1 || s.linhas[0][1] != "2" || s.linhas[0][2] != "2" {
		t.Errorf("pivot conta o mesmo que o agregar: %v, esperava mês 2 e total 2", s.linhas)
	}
	// contar linhas: a medida qtd_linhas dá as 4 em qualquer agregação (a média de «linhas» não diria nada)
	for _, agg := range []string{"", "soma", "media", "contagem"} {
		e = motorDe(t, DefPersonalizado{Agrupar: []string{"loja"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "qtd_linhas", Agregacao: agg}}, linhas)
		s = e.pivot()
		if len(s.linhas) != 1 || s.linhas[0][1] != "4" || s.linhas[0][2] != "4" {
			t.Errorf("pivot de qtd_linhas (%s): %v, esperava mês 4 e total 4", agg, s.linhas)
		}
		if c := s.colunas[1]; c.Tipo != TipoNumero {
			t.Errorf("pivot de qtd_linhas (%s): tipo %s, esperava número", agg, c.Tipo)
		}
	}
	// sem agrupar, o rótulo é o nome da medida, não o id
	s = pivotDe(t, DefPersonalizado{Pivot: &PivotPersonalizado{Data: "data", Medida: "qtd_linhas"}}, linhas)
	if s.colunas[0].Titulo != "Quantidade de linhas" || len(s.linhas) != 1 || s.linhas[0][0] != "Quantidade de linhas" || s.linhas[0][1] != "4" {
		t.Errorf("pivot de qtd_linhas sem agrupar: %v %v", s.colunas, s.linhas)
	}
	// grupo sem nenhum valor preenchido: 0 nos dois, como COUNT(coluna)
	vazias := []map[string]string{linhaMotor("2026-01-10", "A", "", "")}
	e = motorDe(t, DefPersonalizado{Agregacoes: map[string]string{"valor": "contagem"}}, nil)
	agrupado, _ := lerAgregado(t, e.agregar(vazias, []string{"valor"}), "valor")
	s = pivotDe(t, DefPersonalizado{Agrupar: []string{"loja"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "valor", Agregacao: "contagem"}}, vazias)
	if agrupado != "0" || s.linhas[0][1] != "0" || s.linhas[0][2] != "0" {
		t.Errorf("contagem sem valor: agregar %s, pivot %v", agrupado, s.linhas)
	}
}

func TestPlanoTotalComContagemSaiSemCasas(t *testing.T) {
	// A linha de total da coluna com «contagem» sai como inteiro («2»), não como dinheiro («2.00»); duas das três linhas têm número.
	linhas := []map[string]string{linhaMotor("", "A", "10", ""), linhaMotor("", "B", "", ""), linhaMotor("", "C", "5", "")}
	e := motorDe(t, DefPersonalizado{Colunas: []string{"loja", "valor"}, TotalGeral: true, Agregacoes: map[string]string{"valor": "contagem"}}, linhas)
	s := e.executar()
	if len(s.linhas) != 4 || !igualTextos(s.linhas[3], []string{"Total", "2"}) {
		t.Errorf("linhas %v", s.linhas)
	}
}
