package relatorios

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
)

// A conta da análise de despesas (LX-14e) não lê o banco: estes testes montam as despesas na mão.

var (
	fornA = uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	fornB = uuid.MustParse("00000000-0000-0000-0000-00000000000b")
	planX = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	planY = uuid.MustParse("00000000-0000-0000-0000-0000000000a2")
)

func dia(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func desp(forn *uuid.UUID, nome, data, valor string, plano uuid.UUID) financeiro.Despesa {
	return financeiro.Despesa{LancamentoID: uuid.New(), Data: dia(data), Valor: decimal.RequireFromString(valor), PlanoID: plano, Plano: "plano " + plano.String()[30:],
		FornecedorID: forn, Fornecedor: nome, Descricao: "desc " + nome}
}

func TestParetoDespesasCurva(t *testing.T) {
	ds := []financeiro.Despesa{
		desp(&fornA, "Alfa", "2026-12-01", "500.00", planX), desp(&fornB, "Beta", "2026-12-02", "300.00", planX),
		desp(nil, "", "2026-12-03", "150.00", planY), desp(nil, "", "2026-12-04", "50.00", planY),
	}
	l, total, _ := paretoDespesas(ds, porFornecedor)
	if !total.Equal(decimal.NewFromInt(1000)) || len(l) != 3 {
		t.Fatalf("total %s linhas %+v", total, l)
	}
	// 500 (50%) A; 800 (80%) A, exatamente no limite; (sem fornecedor) 200 -> 100% C
	esperado := []struct{ item, valor, pct, acum, classe string }{
		{"Alfa", "500.00", "50.00", "50.00", "A"}, {"Beta", "300.00", "30.00", "80.00", "A"}, {"(sem fornecedor)", "200.00", "20.00", "100.00", "C"},
	}
	for i, e := range esperado {
		g := l[i]
		if g.Item != e.item || g.Valor != e.valor || g.Porcentagem != e.pct || g.Acumulada != e.acum || g.Classe != e.classe || g.Posicao != i+1 {
			t.Errorf("linha %d: %+v, esperado %+v", i, g, e)
		}
	}
	if l[2].Lancamentos != 2 {
		t.Errorf("lançamentos do grupo sem fornecedor: %d", l[2].Lancamentos)
	}
	// B entra até 95%
	ds2 := []financeiro.Despesa{desp(&fornA, "Alfa", "2026-12-01", "900.00", planX), desp(&fornB, "Beta", "2026-12-02", "50.00", planX), desp(nil, "", "2026-12-03", "50.00", planY)}
	l2, _, _ := paretoDespesas(ds2, porFornecedor)
	if l2[0].Classe != "A" || l2[1].Classe != "B" || l2[2].Classe != "C" {
		t.Errorf("classes: %+v", l2)
	}
}

func TestParetoDespesasUmItemSoEhA(t *testing.T) {
	l, total, _ := paretoDespesas([]financeiro.Despesa{desp(&fornA, "Alfa", "2026-12-01", "10.00", planX)}, porPlano)
	if len(l) != 1 || l[0].Classe != "A" || l[0].Acumulada != "100.00" || total.String() != "10" {
		t.Fatalf("%+v %s", l, total)
	}
	if l, total, _ := paretoDespesas(nil, porPlano); len(l) != 0 || !total.IsZero() {
		t.Fatalf("vazio: %+v", l)
	}
}

func TestParetoDespesasAgrupaPorCentroEPlano(t *testing.T) {
	centro := uuid.New()
	a := desp(&fornA, "Alfa", "2026-12-01", "70.00", planX)
	a.CentroID, a.Centro = &centro, "Loja"
	b := desp(&fornB, "Beta", "2026-12-01", "30.00", planY)
	porC, _, _ := paretoDespesas([]financeiro.Despesa{a, b}, porCentro)
	if porC[0].Item != "Loja" || porC[1].Item != "(sem centro de custo)" {
		t.Errorf("centro: %+v", porC)
	}
	porP, _, _ := paretoDespesas([]financeiro.Despesa{a, b, desp(&fornA, "Alfa", "2026-12-09", "5.00", planX)}, porPlano)
	if len(porP) != 2 || porP[0].Valor != "75.00" || porP[0].Lancamentos != 2 {
		t.Errorf("plano: %+v", porP)
	}
}

func meses(forn *uuid.UUID, nome string, ano, de, ate, dia int, valor string) []financeiro.Despesa {
	var out []financeiro.Despesa
	for m := de; m <= ate; m++ {
		out = append(out, desp(forn, nome, fmt.Sprintf("%d-%02d-%02d", ano, m, dia), valor, planX))
	}
	return out
}

func TestRecorrentesDespesas(t *testing.T) {
	ref := dia("2026-12-31")
	aluguel := meses(&fornA, "Imobiliária", 2026, 7, 12, 5, "1000.00")
	aluguel[3].Valor = decimal.RequireFromString("1050.00") // +5%: ainda é o mesmo gasto
	r := recorrentesDespesas(aluguel, ref)
	if len(r) != 1 || r[0].Meses != 6 || r[0].MediaMensal != "1008.33" || r[0].UltimaData != "2026-12-05" || r[0].ProximaData != "2027-01-05" || r[0].UltimoValor != "1000.00" {
		t.Fatalf("%+v", r)
	}
}

func TestRecorrentesDespesasHistoricoCurto(t *testing.T) {
	ref := dia("2026-12-31")
	// 2 meses: sem recorrência
	if r := recorrentesDespesas(meses(&fornA, "Nova", 2026, 11, 12, 10, "80.00"), ref); len(r) != 0 {
		t.Fatalf("2 meses: %+v", r)
	}
	// exatamente 3 meses (mesmo não seguidos): recorrente
	tres := []financeiro.Despesa{desp(&fornA, "Tres", "2026-08-10", "80.00", planX), desp(&fornA, "Tres", "2026-10-10", "80.00", planX), desp(&fornA, "Tres", "2026-12-10", "80.00", planX)}
	if r := recorrentesDespesas(tres, ref); len(r) != 1 || r[0].Meses != 3 || r[0].MediaMensal != "80.00" {
		t.Fatalf("3 meses: %+v", r)
	}
	// 3 meses, mas um fora da janela dos 6 últimos: só 2 dentro
	fora := []financeiro.Despesa{desp(&fornA, "Fora", "2026-05-10", "80.00", planX), desp(&fornA, "Fora", "2026-10-10", "80.00", planX), desp(&fornA, "Fora", "2026-12-10", "80.00", planX)}
	if r := recorrentesDespesas(fora, ref); len(r) != 0 {
		t.Fatalf("fora da janela: %+v", r)
	}
	// sem nenhum dado
	if r := recorrentesDespesas(nil, ref); len(r) != 0 {
		t.Fatalf("vazio: %+v", r)
	}
}

func TestRecorrentesDespesasTolerancia(t *testing.T) {
	ref := dia("2026-12-31")
	// 100, 110 e 90: 110 e 90 estão a 10% de 100 (limite incluso); 110 e 90 entre si estão a 18%, mas a âncora 100 reúne os três
	ok := []financeiro.Despesa{desp(&fornA, "A", "2026-10-10", "100.00", planX), desp(&fornA, "A", "2026-11-10", "110.00", planX), desp(&fornA, "A", "2026-12-10", "90.00", planX)}
	if r := recorrentesDespesas(ok, ref); len(r) != 1 || r[0].Meses != 3 {
		t.Fatalf("±10%% incluso: %+v", r)
	}
	// 100, 112 e 100: 112 passa de 10%; sobram 2 meses de 100
	nao := []financeiro.Despesa{desp(&fornA, "A", "2026-10-10", "100.00", planX), desp(&fornA, "A", "2026-11-10", "112.00", planX), desp(&fornA, "A", "2026-12-10", "100.00", planX)}
	if r := recorrentesDespesas(nao, ref); len(r) != 0 {
		t.Fatalf("passou de 10%%: %+v", r)
	}
}

func TestRecorrentesDespesasDoisGastosDoMesmoFornecedor(t *testing.T) {
	ref := dia("2026-12-31")
	ds := append(meses(&fornA, "Imobiliária", 2026, 8, 12, 5, "2000.00"), meses(&fornA, "Imobiliária", 2026, 8, 12, 20, "350.00")...) // aluguel e condomínio
	r := recorrentesDespesas(ds, ref)
	if len(r) != 2 || r[0].MediaMensal != "2000.00" || r[1].MediaMensal != "350.00" || r[1].Meses != 5 {
		t.Fatalf("%+v", r)
	}
}

func TestRecorrentesDespesasSemFornecedorUsaDescricao(t *testing.T) {
	ref := dia("2026-12-31")
	var ds []financeiro.Despesa
	for _, m := range []string{"2026-10-03", "2026-11-03", "2026-12-03"} {
		d := desp(nil, "", m, "59.90", planX)
		d.Descricao = "Internet"
		ds = append(ds, d)
	}
	other := desp(nil, "", "2026-12-04", "59.90", planX)
	other.Descricao = "Outra coisa"
	ds = append(ds, other)
	r := recorrentesDespesas(ds, ref)
	if len(r) != 1 || r[0].Fornecedor != "Internet" {
		t.Fatalf("%+v", r)
	}
}

func TestProximaDataFimDeMes(t *testing.T) {
	if got := maisUmMes(dia("2026-01-31")).Format("2006-01-02"); got != "2026-02-28" {
		t.Errorf("31/01: %s", got)
	}
	if got := maisUmMes(dia("2026-12-15")).Format("2006-01-02"); got != "2027-01-15" {
		t.Errorf("15/12: %s", got)
	}
}

func TestForaDoPadraoLimiar(t *testing.T) {
	var ds []financeiro.Despesa
	for m := 1; m <= 11; m++ { // 11 lançamentos de 100
		ds = append(ds, desp(&fornA, "Material", fmt.Sprintf("2026-%02d-10", m), "100.00", planX))
	}
	ds = append(ds, desp(&fornA, "Material", "2026-12-10", "1500.00", planX))
	r := foraDoPadrao(ds, dia("2026-12-01"), dia("2026-12-31"))
	// os outros 11 são todos 100 (desvio zero): vale 10% acima da média, 110
	if len(r) != 1 || r[0].Valor != "1500.00" || r[0].Media != "100.00" || r[0].Desvio != "0.00" || r[0].Limite != "110.00" || r[0].Vezes != "15.0" {
		t.Fatalf("%+v", r)
	}
	// o período só mostra o que cai nele: os 100 normais não aparecem, o de dezembro sim; em novembro nada
	if r := foraDoPadrao(ds, dia("2026-11-01"), dia("2026-11-30")); len(r) != 0 {
		t.Fatalf("novembro: %+v", r)
	}
}

func TestForaDoPadraoBordas(t *testing.T) {
	ate := dia("2026-12-31")
	// poucos lançamentos (5 < 6): sem padrão, nada é marcado
	var poucos []financeiro.Despesa
	for m := 8; m <= 11; m++ {
		poucos = append(poucos, desp(&fornA, "X", fmt.Sprintf("2026-%02d-10", m), "100.00", planX))
	}
	poucos = append(poucos, desp(&fornA, "X", "2026-12-10", "5000.00", planX))
	if r := foraDoPadrao(poucos, dia("2026-12-01"), ate); len(r) != 0 {
		t.Fatalf("poucos: %+v", r)
	}
	// todos iguais: desvio zero, nada marcado
	var iguais []financeiro.Despesa
	for m := 6; m <= 12; m++ {
		iguais = append(iguais, desp(&fornA, "X", fmt.Sprintf("2026-%02d-10", m), "100.00", planX))
	}
	if r := foraDoPadrao(iguais, dia("2026-12-01"), ate); len(r) != 0 {
		t.Fatalf("iguais: %+v", r)
	}
	// só valem os 12 meses até o fim do período: lançamentos antigos não formam padrão
	var antigos []financeiro.Despesa
	for m := 1; m <= 5; m++ {
		antigos = append(antigos, desp(&fornA, "X", fmt.Sprintf("2025-%02d-10", m), "100.00", planX))
	}
	antigos = append(antigos, desp(&fornA, "X", "2026-12-10", "5000.00", planX))
	if r := foraDoPadrao(antigos, dia("2026-12-01"), ate); len(r) != 0 {
		t.Fatalf("antigos: %+v", r)
	}
	// o padrão é por conta do plano: uma conta com gasto alto não marca a outra
	var duas []financeiro.Despesa
	for m := 1; m <= 11; m++ {
		duas = append(duas, desp(&fornA, "X", fmt.Sprintf("2026-%02d-10", m), "100.00", planX), desp(&fornA, "Y", fmt.Sprintf("2026-%02d-11", m), "3000.00", planY))
	}
	duas = append(duas, desp(&fornA, "X", "2026-12-10", "1500.00", planX))
	if r := foraDoPadrao(duas, dia("2026-12-01"), ate); len(r) != 1 || r[0].Valor != "1500.00" {
		t.Fatalf("por conta: %+v", r)
	}
}

func TestOcorrenciasJuntaRateio(t *testing.T) {
	id := uuid.New()
	a := financeiro.Despesa{LancamentoID: id, Data: dia("2026-12-01"), Valor: decimal.NewFromInt(60), PlanoID: planX}
	b := financeiro.Despesa{LancamentoID: id, Data: dia("2026-12-01"), Valor: decimal.NewFromInt(40), PlanoID: planY}
	if o := ocorrencias([]financeiro.Despesa{a, b}, false); len(o) != 1 || !o[0].valor.Equal(decimal.NewFromInt(100)) {
		t.Errorf("sem plano: %+v", o)
	}
	if o := ocorrencias([]financeiro.Despesa{a, b}, true); len(o) != 2 {
		t.Errorf("com plano: %+v", o)
	}
}

func TestForaDoPadraoSemOProprioValor(t *testing.T) {
	// 5 normais variando e 1 alto: com o próprio valor na média, o desvio engole o alto e nada é marcado; sem ele, é marcado
	var ds []financeiro.Despesa
	for i, v := range []string{"95.00", "105.00", "100.00", "98.00", "102.00"} {
		ds = append(ds, desp(&fornA, "X", fmt.Sprintf("2026-%02d-10", i+6), v, planX))
	}
	ds = append(ds, desp(&fornA, "X", "2026-12-10", "300.00", planX))
	r := foraDoPadrao(ds, dia("2026-12-01"), dia("2026-12-31"))
	if len(r) != 1 || r[0].Valor != "300.00" || r[0].Media != "100.00" {
		t.Fatalf("n=6: %+v", r)
	}
	// valor dentro de média + 2σ dos outros: não marca
	ds[5].Valor = decimal.RequireFromString("106.00")
	if r := foraDoPadrao(ds, dia("2026-12-01"), dia("2026-12-31")); len(r) != 0 {
		t.Fatalf("dentro do padrão: %+v", r)
	}
}

func TestClasseCurvaLimitesEParidadeComSQL(t *testing.T) {
	total := decimal.NewFromInt(1000)
	casos := []struct {
		pos  int
		acum int64
		want string
	}{{1, 990, "A"}, {2, 800, "A"}, {2, 801, "B"}, {3, 950, "B"}, {3, 951, "C"}, {4, 1000, "C"}}
	for _, c := range casos {
		if got := ClasseCurva(c.pos, decimal.NewFromInt(c.acum), total); got != c.want {
			t.Errorf("pos %d acum %d: %s, esperado %s", c.pos, c.acum, got, c.want)
		}
	}
	// o SQL da curva ABC nasce das mesmas constantes
	for _, parte := range []string{"acum*100<=total*80", "acum*100<=total*95", "pos=1"} {
		if !strings.Contains(sqlClasseCurva, parte) {
			t.Errorf("sqlClasseCurva sem %q: %s", parte, sqlClasseCurva)
		}
	}
}

func TestParetoDespesasForaDaCurva(t *testing.T) {
	ds := []financeiro.Despesa{desp(&fornA, "Alfa", "2026-12-01", "100.00", planX), desp(&fornB, "Beta", "2026-12-02", "40.00", planX), desp(&fornB, "Beta", "2026-12-03", "-60.00", planX)}
	l, total, fora := paretoDespesas(ds, porFornecedor)
	if len(l) != 1 || total.String() != "100" || fora.String() != "-20" {
		t.Fatalf("%+v total %s fora %s", l, total, fora)
	}
}

func TestChaveFornecedorSemParcela(t *testing.T) {
	a, b, c := desp(nil, "", "2026-10-03", "10.00", planX), desp(nil, "", "2026-11-03", "10.00", planX), desp(nil, "", "2026-12-03", "10.00", planX)
	a.Descricao, b.Descricao, c.Descricao = "Internet 1/12", "Internet 2/12", "internet - 03"
	if chaveFornecedor(a) != chaveFornecedor(b) || chaveFornecedor(b) != chaveFornecedor(c) {
		t.Fatalf("%q %q %q", chaveFornecedor(a), chaveFornecedor(b), chaveFornecedor(c))
	}
	if r := recorrentesDespesas([]financeiro.Despesa{a, b, c}, dia("2026-12-31")); len(r) != 1 {
		t.Fatalf("recorrente com parcelas: %+v", r)
	}
}

func TestRecorrentesDespesasCortaEmAte(t *testing.T) {
	// o gasto de dezembro é depois do dia de referência: só 2 meses até lá
	ds := []financeiro.Despesa{desp(&fornA, "A", "2026-10-10", "80.00", planX), desp(&fornA, "A", "2026-11-10", "80.00", planX), desp(&fornA, "A", "2026-12-20", "80.00", planX)}
	if r := recorrentesDespesas(ds, dia("2026-12-15")); len(r) != 0 {
		t.Fatalf("depois de ate: %+v", r)
	}
	if r := recorrentesDespesas(ds, dia("2026-12-31")); len(r) != 1 {
		t.Fatalf("até o fim do mês: %+v", r)
	}
}

func TestMelhorGrupoRecorrenteIgualAForcaBruta(t *testing.T) {
	valores := []string{"100", "104", "95", "180", "190", "200", "101", "98", "500", "99", "210", "100"}
	var os []ocorrencia
	for i, v := range valores {
		os = append(os, ocorrencia{lancamento: uuid.New(), data: dia(fmt.Sprintf("2026-%02d-10", i%6+7)), valor: decimal.RequireFromString(v)})
	}
	_, meses := melhorGrupoRecorrente(os)
	tol := decimal.RequireFromString(recorrenciaTolerancia)
	esperado := 0
	for _, a := range os {
		m := map[int]bool{}
		for _, o := range os {
			if o.valor.Sub(a.valor).Abs().LessThanOrEqual(a.valor.Mul(tol)) {
				m[indiceMesAbs(o.data)] = true
			}
		}
		esperado = max(esperado, len(m))
	}
	if meses != esperado {
		t.Fatalf("janela %d, força bruta %d", meses, esperado)
	}
}

func TestPeriodoDespesas(t *testing.T) {
	if _, _, err := periodoDespesas(map[string]string{"de": "2026-12-10", "ate": "2026-12-01"}); err == nil {
		t.Error("de depois de ate deveria dar erro")
	}
	if _, _, err := periodoDespesas(map[string]string{"de": "2020-01-01", "ate": "2026-12-31"}); err == nil {
		t.Error("mais de 36 meses deveria dar erro")
	}
	de, ate, err := periodoDespesas(map[string]string{"ate": "2026-12-20"})
	if err != nil || de.Format("2006-01-02") != "2026-12-01" || ate.Format("2006-01-02") != "2026-12-20" {
		t.Errorf("padrão: %v %v %v", de, ate, err)
	}
}

func TestLinhasMemOrdemTipada(t *testing.T) {
	cols := []RelatorioColuna{{ID: "valor", Tipo: TipoDinheiro}, {ID: "nome", Tipo: TipoTexto}}
	l := []map[string]string{{"valor": "9.00", "nome": "b"}, {"valor": "100.00", "nome": "A"}, {"valor": "20.00", "nome": "c"}}
	got := linhasMem(Consulta{OrdemSQL: "valor", Desc: true, Limite: 10}, cols, l)
	if got[0]["valor"] != "100.00" || got[2]["valor"] != "9.00" {
		t.Fatalf("numérica: %+v", got)
	}
	got = linhasMem(Consulta{OrdemSQL: "nome", Limite: 2}, cols, l)
	if len(got) != 2 || got[0]["nome"] != "A" {
		t.Fatalf("texto e página: %+v", got)
	}
}
