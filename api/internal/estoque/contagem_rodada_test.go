package estoque

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// O relógio é sempre parâmetro: nada aqui lê time.Now().
var rodadaCfg = CiclicaConfig{FreqADias: 30, FreqBDias: 90, FreqCDias: 180, DivergenciaDias: 14, TamanhoRodada: 30}

// instanteBR é um instante em Brasília (o menosDias conta dias corridos no fuso do próprio instante).
func instanteBR(ano int, mes time.Month, dia, h, m int) time.Time {
	return time.Date(ano, mes, dia, h, m, 0, 0, br.Fuso)
}

func cand(nome, classe string, ultima *time.Time) candidatoCiclico {
	return candidatoCiclico{item: CiclicaItem{ItemID: uuid.New(), Nome: nome}, classe: classe, ultima: ultima}
}

func nomes(is []CiclicaItem) []string {
	out := make([]string, len(is))
	for i, it := range is {
		out[i] = it.Nome
	}
	return out
}

func igualNomes(t *testing.T, got []CiclicaItem, quer ...string) {
	t.Helper()
	if g := nomes(got); fmt.Sprint(g) != fmt.Sprint(quer) {
		t.Fatalf("rodada = %v; quer %v", g, quer)
	}
}

func atras(agora time.Time, dias int) *time.Time {
	t := agora.AddDate(0, 0, -dias)
	return &t
}

func TestEscolherRodadaSemCandidatos(t *testing.T) {
	r, v := escolherRodada(nil, rodadaCfg, instanteBR(2026, 12, 10, 12, 0))
	if r == nil || len(r) != 0 || v != 0 {
		t.Fatalf("rodada = %#v, vencidos = %d; quer lista vazia (não nula) e 0", r, v)
	}
}

func TestEscolherRodadaPrioridade(t *testing.T) {
	agora := instanteBR(2026, 12, 10, 12, 0)
	negativo := cand("negativo", "C", atras(agora, 100))
	negativo.saldo = decimal.NewFromInt(-1)
	diverg := cand("divergência", "C", atras(agora, 100))
	diverg.ajuste = decimal.NewFromInt(2)
	cs := []candidatoCiclico{
		cand("c", "C", atras(agora, 400)),
		cand("b", "B", atras(agora, 400)),
		cand("a", "A", atras(agora, 400)),
		diverg,
		negativo,
	}
	r, v := escolherRodada(cs, rodadaCfg, agora)
	igualNomes(t, r, "negativo", "divergência", "a", "b", "c")
	if v != 5 {
		t.Fatalf("vencidos = %d; quer 5", v)
	}
	motivos := []string{CiclicaMotivoNegativo, CiclicaMotivoDivergencia, CiclicaMotivoCurva, CiclicaMotivoCurva, CiclicaMotivoCurva}
	for i, it := range r {
		if it.Motivo != motivos[i] {
			t.Fatalf("motivo de %s = %q; quer %q", it.Nome, it.Motivo, motivos[i])
		}
	}
}

func TestEscolherRodadaCopiaClasseEUltimaParaOItem(t *testing.T) {
	agora := instanteBR(2026, 12, 10, 12, 0)
	u := atras(agora, 200)
	r, _ := escolherRodada([]candidatoCiclico{cand("x", "B", u)}, rodadaCfg, agora)
	if len(r) != 1 || r[0].Classe != "B" || r[0].UltimaContagem == nil || !r[0].UltimaContagem.Equal(*u) {
		t.Fatalf("item = %+v", r)
	}
}

func TestEscolherRodadaSaldoNegativo(t *testing.T) {
	agora := instanteBR(2026, 12, 10, 12, 0)
	neg := func(nome string, ult *time.Time) candidatoCiclico {
		c := cand(nome, "C", ult)
		c.saldo = decimal.RequireFromString("-0.001")
		return c
	}
	// Nunca contado e negativo: entra como negativo (não há contagem recente).
	r, _ := escolherRodada([]candidatoCiclico{neg("nunca", nil)}, rodadaCfg, agora)
	if len(r) != 1 || r[0].Motivo != CiclicaMotivoNegativo {
		t.Fatalf("nunca contado e negativo: %+v", r)
	}
	// Contado há 1 dia (dentro da janela de divergência): fica de fora, nem pela curva (classe C pede 180 dias).
	r, v := escolherRodada([]candidatoCiclico{neg("recente", atras(agora, 1))}, rodadaCfg, agora)
	if len(r) != 0 || v != 0 {
		t.Fatalf("negativo contado ontem deveria esperar a janela: %+v (vencidos %d)", r, v)
	}
	// Saldo zero não é negativo.
	z := cand("zero", "C", atras(agora, 1))
	if r, _ := escolherRodada([]candidatoCiclico{z}, rodadaCfg, agora); len(r) != 0 {
		t.Fatalf("saldo zero não é negativo: %+v", r)
	}
	// Negativo vence a divergência mesmo com ajuste.
	n := neg("ambos", atras(agora, 30))
	n.ajuste = decimal.NewFromInt(3)
	r, _ = escolherRodada([]candidatoCiclico{n}, rodadaCfg, agora)
	if len(r) != 1 || r[0].Motivo != CiclicaMotivoNegativo {
		t.Fatalf("negativo e divergente: %+v", r)
	}
}

func TestEscolherRodadaDivergencia(t *testing.T) {
	agora := instanteBR(2026, 12, 10, 12, 0)
	com := func(nome string, ult *time.Time, ajuste string) candidatoCiclico {
		c := cand(nome, "C", ult)
		c.ajuste = decimal.RequireFromString(ajuste)
		return c
	}
	// Divergência antiga (fora da janela de 14 dias): volta, antes da classe A.
	r, _ := escolherRodada([]candidatoCiclico{cand("a", "A", atras(agora, 400)), com("diverge", atras(agora, 15), "-4")}, rodadaCfg, agora)
	igualNomes(t, r, "diverge", "a")
	if r[0].Motivo != CiclicaMotivoDivergencia {
		t.Fatalf("motivo = %q", r[0].Motivo)
	}
	// Divergência recente (contado há 13 dias): espera; a curva C só pede com 180 dias.
	if r, _ := escolherRodada([]candidatoCiclico{com("recente", atras(agora, 13), "5")}, rodadaCfg, agora); len(r) != 0 {
		t.Fatalf("divergência recente deveria esperar: %+v", r)
	}
	// Nunca contado com ajuste (dado inconsistente): não é divergência; cai na curva.
	r, _ = escolherRodada([]candidatoCiclico{com("nunca", nil, "5")}, rodadaCfg, agora)
	if len(r) != 1 || r[0].Motivo != CiclicaMotivoCurva {
		t.Fatalf("nunca contado com ajuste: %+v", r)
	}
	// Ajuste zero (bateu) não é divergência.
	if r, _ := escolherRodada([]candidatoCiclico{com("bateu", atras(agora, 15), "0")}, rodadaCfg, agora); len(r) != 0 {
		t.Fatalf("ajuste zero fora da curva não entra: %+v", r)
	}
}

func TestEscolherRodadaJanelaPorClasse(t *testing.T) {
	agora := instanteBR(2026, 12, 10, 12, 0)
	cs := []candidatoCiclico{
		cand("A em dia", "A", atras(agora, 29)), cand("A vencido", "A", atras(agora, 31)),
		cand("B em dia", "B", atras(agora, 89)), cand("B vencido", "B", atras(agora, 91)),
		cand("C em dia", "C", atras(agora, 179)), cand("C vencido", "C", atras(agora, 181)),
	}
	r, v := escolherRodada(cs, rodadaCfg, agora)
	igualNomes(t, r, "A vencido", "B vencido", "C vencido")
	if v != 3 {
		t.Fatalf("vencidos = %d; quer 3", v)
	}
}

func TestEscolherRodadaNuncaContadoDepoisMaisAntigoDepoisNome(t *testing.T) {
	agora := instanteBR(2026, 12, 10, 12, 0)
	cs := []candidatoCiclico{
		cand("zeta antigo", "A", atras(agora, 100)),
		cand("beta velho", "A", atras(agora, 300)),
		cand("beta nunca", "A", nil),
		cand("alfa nunca", "A", nil),
		cand("alfa velho", "A", atras(agora, 300)),
	}
	r, _ := escolherRodada(cs, rodadaCfg, agora)
	igualNomes(t, r, "alfa nunca", "beta nunca", "alfa velho", "beta velho", "zeta antigo")
}

func TestEscolherRodadaEmpatePorNomeMantemAOrdemDeEntrada(t *testing.T) {
	agora := instanteBR(2026, 12, 10, 12, 0)
	a, b := cand("igual", "A", nil), cand("igual", "A", nil)
	r, _ := escolherRodada([]candidatoCiclico{a, b}, rodadaCfg, agora)
	if len(r) != 2 || r[0].ItemID != a.item.ItemID || r[1].ItemID != b.item.ItemID {
		t.Fatalf("empate total deve manter a ordem de entrada (ordenação estável): %+v", r)
	}
}

func TestEscolherRodadaCorteConsideraVencidosAntes(t *testing.T) {
	agora := instanteBR(2026, 12, 10, 12, 0)
	var cs []candidatoCiclico
	for i := 0; i < 5; i++ {
		cs = append(cs, cand(fmt.Sprintf("p%d", i), "A", nil))
	}
	cs = append(cs, cand("em dia", "A", atras(agora, 1)))
	cfg := rodadaCfg
	cfg.TamanhoRodada = 2
	r, v := escolherRodada(cs, cfg, agora)
	igualNomes(t, r, "p0", "p1")
	if v != 5 {
		t.Fatalf("vencidos = %d; quer 5 (conta antes do corte, sem o que está em dia)", v)
	}
	// Tamanho maior que os vencidos: devolve todos.
	cfg.TamanhoRodada = 50
	if r, v := escolherRodada(cs, cfg, agora); len(r) != 5 || v != 5 {
		t.Fatalf("rodada = %d, vencidos = %d; quer 5 e 5", len(r), v)
	}
	// Tamanho zero: rodada vazia (não nula), e os vencidos continuam contados.
	cfg.TamanhoRodada = 0
	if r, v := escolherRodada(cs, cfg, agora); r == nil || len(r) != 0 || v != 5 {
		t.Fatalf("tamanho 0: rodada = %#v, vencidos = %d", r, v)
	}
}

// A fronteira da janela, perto da meia-noite de Brasília: «vencido» é `!ultima.After(agora - N dias)`, então contado
// exatamente N dias antes já deve; um instante depois, não.
func TestEscolherRodadaFronteiraPertoDaMeiaNoiteDeBrasilia(t *testing.T) {
	casos := []struct {
		nome  string
		agora time.Time
	}{
		{"23h50 de Brasília", instanteBR(2026, 12, 10, 23, 50)},
		{"00h10 de Brasília", instanteBR(2026, 12, 10, 0, 10)},
		{"o mesmo 23h50 escrito em UTC (já é o dia seguinte lá)", instanteBR(2026, 12, 10, 23, 50).UTC()},
		{"00h10 de Brasília escrito em UTC (ainda é o dia anterior lá)", instanteBR(2026, 12, 10, 0, 10).UTC()},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			exato := menosDias(c.agora, rodadaCfg.FreqADias)
			depois := exato.Add(time.Nanosecond)
			antes := exato.Add(-time.Nanosecond)
			if r, _ := escolherRodada([]candidatoCiclico{cand("exato", "A", &exato)}, rodadaCfg, c.agora); len(r) != 1 {
				t.Fatalf("contado exatamente 30 dias antes deveria vencer: %+v", r)
			}
			if r, _ := escolherRodada([]candidatoCiclico{cand("antes", "A", &antes)}, rodadaCfg, c.agora); len(r) != 1 {
				t.Fatalf("contado um instante antes da janela deveria vencer: %+v", r)
			}
			if r, _ := escolherRodada([]candidatoCiclico{cand("depois", "A", &depois)}, rodadaCfg, c.agora); len(r) != 0 {
				t.Fatalf("contado um instante depois da janela ainda está em dia: %+v", r)
			}
		})
	}
	// 23h59 de 10/11 contra «agora» 00h10 de 10/12: a janela de 30 dias começa em 00h10 de 10/11, então ainda está em dia.
	agora := instanteBR(2026, 12, 10, 0, 10)
	ult := instanteBR(2026, 11, 10, 23, 59)
	if r, _ := escolherRodada([]candidatoCiclico{cand("x", "A", &ult)}, rodadaCfg, agora); len(r) != 0 {
		t.Fatalf("23h59 de 10/11 está dentro dos 30 dias de 00h10 de 10/12: %+v", r)
	}
}

// menosDias soma dias de calendário no fuso do próprio instante (não 24 h por dia): na virada do horário de verão de 2018 a
// diferença em instantes é de 30 dias e 1 hora. Sem DST hoje no Brasil, só vale para dados e relógios antigos.
func TestMenosDiasContaDiasCorridosNoFusoDoInstante(t *testing.T) {
	agora := time.Date(2018, 11, 5, 0, 30, 0, 0, br.Fuso)
	if _, off := agora.Zone(); off != -2*3600 {
		t.Skip("o fuso carregado não tem o horário de verão de 2018 (sem tzdata completo)")
	}
	got := menosDias(agora, 30)
	quer := time.Date(2018, 10, 6, 0, 30, 0, 0, br.Fuso)
	if !got.Equal(quer) {
		t.Fatalf("menosDias = %s; quer %s", got, quer)
	}
	if d := agora.Sub(got); d != 30*24*time.Hour-time.Hour {
		t.Fatalf("a diferença deveria ser 30 dias menos 1 h (a virada do horário de verão); deu %s", d)
	}
	// Em UTC não há virada: são exatamente 30×24 h.
	if u := menosDias(agora.UTC(), 30); !u.Equal(agora.Add(-30 * 24 * time.Hour)) {
		t.Fatalf("em UTC são exatamente 30×24 h: %s", u)
	}
}

func TestEscolherRodadaClasseDesconhecidaUsaAFrequenciaDaC(t *testing.T) {
	agora := instanteBR(2026, 12, 10, 12, 0)
	// «D» não existe na curva (só A, B e C), mas a janela cai na da classe C e o rank passa de C: vem depois dela.
	cs := []candidatoCiclico{cand("d", "D", atras(agora, 181)), cand("c", "C", atras(agora, 181))}
	r, _ := escolherRodada(cs, rodadaCfg, agora)
	igualNomes(t, r, "c", "d")
	if r, _ := escolherRodada([]candidatoCiclico{cand("d", "D", atras(agora, 179))}, rodadaCfg, agora); len(r) != 0 {
		t.Fatalf("classe D usa a janela de 180 dias: %+v", r)
	}
}

// Classe fora de A/B/C (vazia, minúscula, «D»…) vale C dentro de escolherRodada, como sugerirCiclica já faz (ROB-120): antes, a classe
// vazia fazia `c.classe[0]` entrar em pânico e a minúscula dava prioridade negativa, que furava a ordem.
func TestEscolherRodadaClasseForaDeABCValeC(t *testing.T) {
	agora := instanteBR(2026, 12, 10, 12, 0)
	for _, classe := range []string{"", "a", "b", "D", "x"} {
		r, venc := escolherRodada([]candidatoCiclico{cand("nunca contado", classe, nil)}, rodadaCfg, agora)
		if len(r) != 1 || venc != 1 || r[0].Classe != "C" || r[0].Motivo != CiclicaMotivoCurva {
			t.Errorf("classe %q nunca contada: %+v (vencidos %d), queria um item de classe C pela curva", classe, r, venc)
		}
		r, _ = escolherRodada([]candidatoCiclico{cand("vencido", classe, atras(agora, 400))}, rodadaCfg, agora)
		if len(r) != 1 || r[0].Classe != "C" {
			t.Errorf("classe %q vencida: %+v, queria um item de classe C", classe, r)
		}
		// Janela da C (180 dias): 179 dias atrás ainda está em dia.
		if r, _ := escolherRodada([]candidatoCiclico{cand("em dia", classe, atras(agora, 179))}, rodadaCfg, agora); len(r) != 0 {
			t.Errorf("classe %q em dia usa a janela da C: %+v", classe, r)
		}
	}
	// A minúscula não fura a ordem: perde para a classe A, que vem primeiro, e empata com a C pelo nome.
	cs := []candidatoCiclico{cand("c", "C", nil), cand("a minúscula", "a", nil), cand("A", "A", nil)}
	r, _ := escolherRodada(cs, rodadaCfg, agora)
	igualNomes(t, r, "A", "a minúscula", "c")
}

// diasDa: a frequência de cada classe; o que não é A nem B usa a da C.
func TestDiasDaClasse(t *testing.T) {
	for classe, quer := range map[string]int{"A": 30, "B": 90, "C": 180, "": 180, "D": 180, "a": 180} {
		if got := rodadaCfg.diasDa(classe); got != quer {
			t.Errorf("diasDa(%q) = %d; quer %d", classe, got, quer)
		}
	}
}

// qtdStr: a quantidade que a contagem mostra, em 3 casas, sem zeros à direita.
func TestQtdStr(t *testing.T) {
	casos := map[string]string{
		"0":         "0",
		"2":         "2",
		"2.50":      "2.5",
		"2.5000":    "2.5",
		"1.2344":    "1.234",
		"1.2345":    "1.235",
		"1.2346":    "1.235",
		"-1.2345":   "-1.235",
		"0.0004":    "0",
		"0.0005":    "0.001",
		"1000.0005": "1000.001",
		"10":        "10",
		"100":       "100",
	}
	for in, quer := range casos {
		if got := qtdStr(decimal.RequireFromString(in)); got != quer {
			t.Errorf("qtdStr(%s) = %q; quer %q", in, got, quer)
		}
	}
}
