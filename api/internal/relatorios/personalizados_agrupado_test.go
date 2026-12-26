package relatorios

import (
	"context"
	"slices"
	"strconv"
	"testing"
)

// TEST-128: `agrupado`, os totais do relatório personalizado. Usa a fonte e os auxiliares de personalizados_motor_test.go.

func linhasIguais(t *testing.T, s saidaMotor, quer [][]string, tipos []string) {
	t.Helper()
	if len(s.linhas) != len(quer) {
		t.Fatalf("%d linhas, esperava %d:\n%q", len(s.linhas), len(quer), s.linhas)
	}
	for i := range quer {
		if !igualTextos(s.linhas[i], quer[i]) {
			t.Errorf("linha %d: %q, esperava %q", i, s.linhas[i], quer[i])
		}
	}
	if !igualTextos(s.tipos, tipos) {
		t.Errorf("tipos %q, esperava %q", s.tipos, tipos)
	}
}

func pontos(t *testing.T, s saidaMotor, quer ...PontoPersonalizado) {
	t.Helper()
	if !slices.Equal(s.grafico, quer) {
		t.Errorf("gráfico %v, esperava %v", s.grafico, quer)
	}
}

func TestAgrupadoDoisNiveisComNulosSubtotaisETotal(t *testing.T) {
	e := motorDe(t, DefPersonalizado{
		Colunas: []string{"loja", "data", "valor", "custo"}, Agrupar: []string{"loja", "data"},
		Agregacoes: map[string]string{"custo": "media"}, TotalGeral: true,
	}, []map[string]string{
		linhaMotor("", "Norte", "5", ""),
		linhaMotor("2026-03-02", "Centro", "", "10"),
		linhaMotor("2026-03-01T10:00:00", "Centro", "100", "60"),
		linhaMotor("2026-03-01", "Centro", "50", "70"),
		linhaMotor("2026-03-01", " ", "30", "20"),
	})
	s := e.executar()
	if got := idsColunas(s.colunas); !igualTextos(got, []string{"loja", "data", "valor", "custo", "qtd_linhas"}) {
		t.Fatalf("colunas %q", got)
	}
	linhasIguais(t, s, [][]string{
		{"(sem valor)", "2026-03-01", "30.00", "20.00", "1"},
		{"(sem valor)", "Subtotal", "30.00", "20.00", "1"},
		// a data com hora entra no mesmo dia; (60+70)/2 = 65
		{"Centro", "2026-03-01", "150.00", "65.00", "2"},
		{"Centro", "2026-03-02", "0.00", "10.00", "1"},
		// média das LINHAS, (60+70+10)/3 = 46,666… → 46,67, e não a média das médias (37,50)
		{"Centro", "Subtotal", "150.00", "46.67", "3"},
		// sem nenhum custo, a média fica vazia (não vira zero)
		{"Norte", "(sem valor)", "5.00", "", "1"},
		{"Norte", "Subtotal", "5.00", "", "1"},
		// total: 30+100+50+5 = 185; custo (20+60+70+10)/4 = 40
		{"Total", "", "185.00", "40.00", "5"},
	}, []string{LinhaDado, LinhaSubtotal, LinhaDado, LinhaDado, LinhaSubtotal, LinhaDado, LinhaSubtotal, LinhaTotal})
	// o gráfico é a primeira medida por 1º grupo, do maior para o menor
	pontos(t, s, PontoPersonalizado{"Centro", "150.00"}, PontoPersonalizado{"(sem valor)", "30.00"}, PontoPersonalizado{"Norte", "5.00"})
}

func TestAgrupadoDoisNiveisOrdenaDentroDoPrimeiroGrupo(t *testing.T) {
	linhas := []map[string]string{
		linhaMotor("2026-03-01", "B", "1", ""), linhaMotor("2026-03-02", "B", "9", ""),
		linhaMotor("2026-03-01", "A", "5", ""), linhaMotor("2026-03-02", "A", "3", ""),
	}
	s := motorDe(t, DefPersonalizado{Colunas: []string{"valor"}, Agrupar: []string{"loja", "data"}, OrdenarPor: "valor", Desc: true}, linhas).executar()
	// o 1º grupo segue em ordem crescente; «maior primeiro» vale só dentro dele
	linhasIguais(t, s, [][]string{
		{"A", "2026-03-01", "5.00", "1"}, {"A", "2026-03-02", "3.00", "1"}, {"A", "Subtotal", "8.00", "2"},
		{"B", "2026-03-02", "9.00", "1"}, {"B", "2026-03-01", "1.00", "1"}, {"B", "Subtotal", "10.00", "2"},
	}, []string{LinhaDado, LinhaDado, LinhaSubtotal, LinhaDado, LinhaDado, LinhaSubtotal})
}

// ROB-155: com dois agrupamentos, ordenar pela 1ª coluna de agrupamento vale nos dois sentidos (antes o decrescente era ignorado);
// os subtotais seguem juntos e sem repetir, e o 2º nível continua em ordem crescente.
func TestAgrupadoDoisNiveisOrdenaOPrimeiroNivelNosDoisSentidos(t *testing.T) {
	linhas := []map[string]string{
		linhaMotor("2026-03-02", "B", "1", ""), linhaMotor("2026-03-01", "B", "9", ""),
		linhaMotor("2026-03-02", "A", "5", ""), linhaMotor("2026-03-01", "A", "3", ""),
		linhaMotor("2026-03-01", "C", "4", ""),
	}
	for _, c := range []struct {
		nome   string
		desc   bool
		quer   [][]string
		tiposQ []string
	}{
		{"crescente", false, [][]string{
			{"A", "2026-03-01", "3.00", "1"}, {"A", "2026-03-02", "5.00", "1"}, {"A", "Subtotal", "8.00", "2"},
			{"B", "2026-03-01", "9.00", "1"}, {"B", "2026-03-02", "1.00", "1"}, {"B", "Subtotal", "10.00", "2"},
			{"C", "2026-03-01", "4.00", "1"}, {"C", "Subtotal", "4.00", "1"},
		}, []string{LinhaDado, LinhaDado, LinhaSubtotal, LinhaDado, LinhaDado, LinhaSubtotal, LinhaDado, LinhaSubtotal}},
		{"decrescente", true, [][]string{
			{"C", "2026-03-01", "4.00", "1"}, {"C", "Subtotal", "4.00", "1"},
			{"B", "2026-03-01", "9.00", "1"}, {"B", "2026-03-02", "1.00", "1"}, {"B", "Subtotal", "10.00", "2"},
			{"A", "2026-03-01", "3.00", "1"}, {"A", "2026-03-02", "5.00", "1"}, {"A", "Subtotal", "8.00", "2"},
		}, []string{LinhaDado, LinhaSubtotal, LinhaDado, LinhaDado, LinhaSubtotal, LinhaDado, LinhaDado, LinhaSubtotal}},
	} {
		t.Run(c.nome, func(t *testing.T) {
			s := motorDe(t, DefPersonalizado{Colunas: []string{"valor"}, Agrupar: []string{"loja", "data"}, OrdenarPor: "loja", Desc: c.desc}, linhas).executar()
			linhasIguais(t, s, c.quer, c.tiposQ)
		})
	}
}

func TestAgrupadoUmNivelAgregacoesEFormula(t *testing.T) {
	linhas := []map[string]string{
		linhaMotor("", "Sul", "10", "1"), linhaMotor("", "Sul", "", "2"), linhaMotor("", "Sul", "20.01", "4"),
		linhaMotor("", "Leste", "100", "40"),
	}
	def := DefPersonalizado{Colunas: []string{"valor", "custo"}, Agrupar: []string{"loja"}, OrdenarPor: "f1", Desc: true, TotalGeral: true,
		Agregacoes: map[string]string{"valor": "contagem", "custo": "max"}}
	s := motorDe(t, def, linhas, FormulaPersonalizada{ID: "f1", Titulo: "Dobro", Expressao: "[custo]*2", Tipo: TipoDinheiro}).executar()
	if got := idsColunas(s.colunas); !igualTextos(got, []string{"loja", "valor", "custo", "qtd_linhas", "f1"}) {
		t.Fatalf("colunas %q", got)
	}
	// a contagem deixa de ser dinheiro e sai sem casas; a célula vazia não é contada, a linha é
	if s.colunas[1].Tipo != TipoNumero || s.colunas[2].Tipo != TipoDinheiro || s.colunas[4].Tipo != TipoDinheiro {
		t.Errorf("tipos das colunas: %+v", s.colunas)
	}
	// a fórmula é calculada sobre o agregado (max), não somada linha a linha
	linhasIguais(t, s, [][]string{
		{"Leste", "1", "40.00", "1", "80.00"},
		{"Sul", "2", "4.00", "3", "8.00"},
		{"Total", "3", "40.00", "4", "80.00"},
	}, []string{LinhaDado, LinhaDado, LinhaTotal})

	def = DefPersonalizado{Colunas: []string{"valor", "custo"}, Agrupar: []string{"loja"},
		Agregacoes: map[string]string{"valor": "media", "custo": "min"}}
	s = motorDe(t, def, linhas).executar()
	// sem ordenação pedida, vai pela chave; média de 10 e 20,01 = 15,005 → 15,01
	linhasIguais(t, s, [][]string{{"Leste", "100.00", "40.00", "1"}, {"Sul", "15.01", "1.00", "3"}}, []string{LinhaDado, LinhaDado})
	pontos(t, s, PontoPersonalizado{"Leste", "100.00"}, PontoPersonalizado{"Sul", "15.01"})
}

func TestAgrupadoSemColunaNumericaContaAsLinhas(t *testing.T) {
	s := motorDe(t, DefPersonalizado{Colunas: []string{"loja"}, Agrupar: []string{"loja"}, TotalGeral: true}, []map[string]string{
		linhaMotor("", "A", "1", ""), linhaMotor("", "B", "1", ""), linhaMotor("", "B", "1", ""),
	}).executar()
	linhasIguais(t, s, [][]string{{"A", "1"}, {"B", "2"}, {"Total", "3"}}, []string{LinhaDado, LinhaDado, LinhaTotal})
	pontos(t, s, PontoPersonalizado{"B", "2.00"}, PontoPersonalizado{"A", "1.00"})
}

func TestAgrupadoSemLinhasNaoTemTotalNemGrafico(t *testing.T) {
	s := motorDe(t, DefPersonalizado{Colunas: []string{"valor"}, Agrupar: []string{"loja"}, TotalGeral: true}, nil).executar()
	if len(s.linhas) != 0 || len(s.tipos) != 0 || len(s.grafico) != 0 {
		t.Errorf("linhas %q, tipos %q, gráfico %v", s.linhas, s.tipos, s.grafico)
	}
}

func TestAgrupadoParaQuandoOPrazoAcaba(t *testing.T) {
	var linhas []map[string]string
	for i := range 600 {
		linhas = append(linhas, linhaMotor("", "loja "+strconv.Itoa(i), "1", ""))
	}
	e := motorDe(t, DefPersonalizado{Colunas: []string{"valor"}, Agrupar: []string{"loja"}, TotalGeral: true}, linhas)
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()
	e.ctx = ctx
	s := e.executar()
	if e.err == nil || len(s.linhas) != 0 {
		t.Fatalf("com o prazo estourado: erro %v e %d linhas", e.err, len(s.linhas))
	}
}

// ROB-153 (era o defeito conhecido do TEST-128): nomes que só diferem no acento ou na caixa são grupos separados e cada um
// sai junto, na ordem de br.CompararNome. Cada subtotal sai uma vez, e o gráfico tem uma barra por nome.
func TestAgrupadoNomesQueSoDiferemNoAcentoOuNaCaixaNaoSeMisturam(t *testing.T) {
	s := motorDe(t, DefPersonalizado{Colunas: []string{"valor"}, Agrupar: []string{"loja", "data"}, TotalGeral: true}, []map[string]string{
		linhaMotor("2026-03-01", "João", "1", ""), linhaMotor("2026-03-02", "Joao", "10", ""),
		linhaMotor("2026-03-03", "João", "100", ""), linhaMotor("2026-03-02", "joao", "1000", ""),
	}).executar()
	linhasIguais(t, s, [][]string{
		{"Joao", "2026-03-02", "10.00", "1"},
		{"Joao", "Subtotal", "10.00", "1"},
		{"João", "2026-03-01", "1.00", "1"},
		{"João", "2026-03-03", "100.00", "1"},
		{"João", "Subtotal", "101.00", "2"},
		{"joao", "2026-03-02", "1000.00", "1"},
		{"joao", "Subtotal", "1000.00", "1"},
		{"Total", "", "1111.00", "4"},
	}, []string{LinhaDado, LinhaSubtotal, LinhaDado, LinhaDado, LinhaSubtotal, LinhaDado, LinhaSubtotal, LinhaTotal})
	pontos(t, s, PontoPersonalizado{"joao", "1000.00"}, PontoPersonalizado{"João", "101.00"}, PontoPersonalizado{"Joao", "10.00"})
}

// ROB-153: ordenando pela própria coluna de agrupamento, o desempate por acento e caixa segue o sentido pedido.
func TestAgrupadoOrdemDecrescentePelaChaveInverteTambemOAcento(t *testing.T) {
	linhas := []map[string]string{
		linhaMotor("", "João", "1", ""), linhaMotor("", "joao", "2", ""), linhaMotor("", "Joao", "3", ""),
	}
	s := motorDe(t, DefPersonalizado{Colunas: []string{"valor"}, Agrupar: []string{"loja"}, OrdenarPor: "loja", Desc: true}, linhas).executar()
	linhasIguais(t, s, [][]string{{"joao", "2.00", "1"}, {"João", "1.00", "1"}, {"Joao", "3.00", "1"}},
		[]string{LinhaDado, LinhaDado, LinhaDado})
}

// ROB-153 (era o defeito conhecido do TEST-128): agrupando por coluna numérica ou de dinheiro, o gráfico mede a primeira
// coluna numérica que não é de agrupamento; sem nenhuma, a quantidade de linhas.
func TestAgrupadoPorNumeroDesenhaAMedidaNoGrafico(t *testing.T) {
	linhas := []map[string]string{
		{"qtd": "2", "valor": "100"}, {"qtd": "10", "valor": "5"}, {"qtd": "10", "valor": "1"},
	}
	s := motorDe(t, DefPersonalizado{Colunas: []string{"qtd", "valor"}, Agrupar: []string{"qtd"}}, linhas).executar()
	linhasIguais(t, s, [][]string{{"2", "100.00", "1"}, {"10", "6.00", "2"}}, []string{LinhaDado, LinhaDado})
	pontos(t, s, PontoPersonalizado{"2", "100.00"}, PontoPersonalizado{"10", "6.00"})

	// sem outra coluna numérica, conta as linhas
	s = motorDe(t, DefPersonalizado{Colunas: []string{"qtd"}, Agrupar: []string{"qtd"}}, linhas).executar()
	pontos(t, s, PontoPersonalizado{"10", "2.00"}, PontoPersonalizado{"2", "1.00"})

	// dois níveis: o gráfico sai da linha de subtotal, que também começa pela chave
	s = motorDe(t, DefPersonalizado{Colunas: []string{"valor"}, Agrupar: []string{"qtd", "loja"}}, linhas).executar()
	pontos(t, s, PontoPersonalizado{"2", "100.00"}, PontoPersonalizado{"10", "6.00"})
}
