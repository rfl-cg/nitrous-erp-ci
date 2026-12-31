package relatorios

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
)

func TestPreverMeses(t *testing.T) {
	d := func(v string) decimal.Decimal { return decimal.RequireFromString(v) }
	mes := func(a int, m time.Month) time.Time { return time.Date(a, m, 1, 0, 0, 0, 0, time.UTC) }
	hoje := time.Date(2099, 3, 10, 0, 0, 0, 0, time.UTC)

	// o histórico começa no primeiro mês com movimento e os meses vazios do meio valem zero
	h := MesesFechados(hoje, []financeiro.CaixaMes{{Mes: mes(2098, 11), Recebido: d("100")}, {Mes: mes(2099, 1), Recebido: d("300"), Pago: d("50")}, {Mes: mes(2099, 3), Recebido: d("999")}})
	if len(h) != 4 || !h[0].Mes.Equal(mes(2098, 11)) || !h[1].Recebido.IsZero() || !h[2].Recebido.Equal(d("300")) || !h[3].Mes.Equal(mes(2099, 2)) || !h[3].Recebido.IsZero() {
		t.Fatalf("meses fechados: %+v", h)
	}
	if MesesFechados(hoje, nil) != nil || PreverMeses(hoje, h[:2]) != nil {
		t.Fatal("sem 3 meses não há estimativa")
	}

	// 3 meses: estima, mas ainda não há o que conferir
	p := PreverMeses(hoje, h[1:])
	if len(p) != 3 || !p[0].Mes.Equal(mes(2099, 4)) || !p[2].Mes.Equal(mes(2099, 6)) || !p[0].Receitas.Equal(d("100")) || p[0].Testes != 0 || p[0].ErroReceitas.TemPct {
		t.Fatalf("curto: %+v", p)
	}

	// 7 meses subindo de 100 em 100: a média dos 3 últimos (600) e o erro por distância (a 2, 3 e 4 meses do fim da janela:
	// a média fica 300, 400 e 500 abaixo do que aconteceu)
	var longo []financeiro.CaixaMes
	for i := range 7 {
		longo = append(longo, financeiro.CaixaMes{Mes: mes(2098, time.Month(8+i)), Recebido: decimal.NewFromInt(int64(100 * (i + 1))), Pago: d("10")})
	}
	p = PreverMeses(hoje, longo)
	for i, quer := range []struct {
		erro, pct string
		testes    int
	}{{"300", "50", 3}, {"400", "62", 2}, {"500", "71", 1}} {
		m := p[i]
		if !m.Receitas.Equal(d("600")) || !m.Despesas.Equal(d("10")) || !m.Resultado.Equal(d("590")) || m.Testes != quer.testes ||
			!m.ErroReceitas.Medio.Equal(d(quer.erro)) || !m.ErroReceitas.Pct.Equal(d(quer.pct)) || !m.ErroDespesas.Medio.IsZero() || !m.ErroSaldo.Medio.Equal(d(quer.erro)) {
			t.Fatalf("mês %d: %+v", i+1, m)
		}
	}

	// partida no futuro: o corte é o dia de hoje, e o erro se mede na distância real até o mês previsto
	futuro := time.Date(2099, 9, 10, 0, 0, 0, 0, time.UTC)
	if c := corteDaPrevisao(futuro, hoje); !c.Equal(hoje) {
		t.Fatalf("corte no futuro: %v", c)
	}
	if c := corteDaPrevisao(mes(2098, 5), hoje); !c.Equal(mes(2098, 5)) {
		t.Fatalf("corte no passado: %v", c)
	}
	p = PreverMeses(futuro, longo)
	if !p[0].Mes.Equal(mes(2099, 10)) || !p[0].Receitas.Equal(d("600")) || p[0].Testes != 0 || p[2].Testes != 0 {
		t.Fatalf("previsão com partida no futuro: %+v", p)
	}
}
