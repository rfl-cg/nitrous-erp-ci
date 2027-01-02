package cobranca

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

// TEST-105: encargosDe é a decisão «cobra ou não cobra, e por quê» de uma conta já carregada. Sem banco: a conta, a política e o
// dia do pagamento entram por parâmetro (nada de relógio).

func contaTeste(tipo, origem, saldo string, cancelada bool) contaCobranca {
	return contaCobranca{tipo: tipo, origem: origem, vencimento: data("2026-11-01"), saldo: d(saldo), cancelada: cancelada}
}

func diaFuso(a, m, dia, hora int) time.Time {
	return time.Date(a, time.Month(m), dia, hora, 30, 0, 0, br.Fuso)
}

const (
	motivoNaoCobravel = "Só conta a receber de cliente tem multa e juros de atraso."
	motivoSemSaldo    = "A conta não tem saldo em aberto."
	motivoDesligada   = "A loja não ativou multa e juros de atraso."
)

func TestEncargosDeMotivos(t *testing.T) {
	ligada := pol("2", "1", 0, "100")
	desligada := Politica{MultaPct: d("2"), JurosMesPct: d("1"), TetoPct: d("100")}
	pago := diaFuso(2026, 11, 11, 10) // 10 dias depois do vencimento
	casos := []struct {
		nome   string
		c      contaCobranca
		p      Politica
		motivo string
	}{
		{"conta a pagar", contaTeste("pagar", "manual", "500", false), ligada, motivoNaoCobravel},
		{"crédito de devolução de compra", contaTeste("receber", "devolucao_compra", "500", false), ligada, motivoNaoCobravel},
		{"cancelada", contaTeste("receber", "venda", "500", true), ligada, motivoSemSaldo},
		{"saldo zero", contaTeste("receber", "venda", "0", false), ligada, motivoSemSaldo},
		{"política desligada", contaTeste("receber", "venda", "500", false), desligada, motivoDesligada},
		// A ordem em que o código dá o motivo: não cobrável › sem saldo › política desligada.
		{"a pagar, cancelada e desligada: o motivo é não cobrável", contaTeste("pagar", "manual", "0", true), desligada, motivoNaoCobravel},
		{"devolução de compra sem saldo: o motivo é não cobrável", contaTeste("receber", "devolucao_compra", "0", false), ligada, motivoNaoCobravel},
		{"cancelada e desligada: o motivo é sem saldo", contaTeste("receber", "venda", "500", true), desligada, motivoSemSaldo},
		{"saldo zero e desligada: o motivo é sem saldo", contaTeste("receber", "venda", "0", false), desligada, motivoSemSaldo},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			e := encargosDe(c.c, c.p, pago, d("0"))
			if e.Aplicavel || e.Motivo != c.motivo {
				t.Fatalf("aplicavel=%v motivo=%q; esperava não aplicável com %q", e.Aplicavel, e.Motivo, c.motivo)
			}
			if e.Multa != "0.00" || e.Juros != "0.00" || e.Total != "0.00" || e.TetoAplicado {
				t.Fatalf("sem encargo: multa=%s juros=%s total=%s teto=%v", e.Multa, e.Juros, e.Total, e.TetoAplicado)
			}
			// Os dias de atraso vêm do cálculo, mesmo sem cobrança (a tela mostra «10 dias»).
			if e.DiasAtraso != 10 {
				t.Fatalf("dias de atraso %d; esperava 10", e.DiasAtraso)
			}
		})
	}
}

func TestEncargosDeValores(t *testing.T) {
	casos := []struct {
		nome       string
		c          contaCobranca
		p          Politica
		pago, base string
		dias       int
		multa, jur string
		total      string
		teto       bool
		baseTexto  string
	}{
		{"sem base explícita cobra sobre o saldo", contaTeste("receber", "venda", "500", false), pol("2", "1", 0, "100"), "2026-11-11", "0", 10, "10.00", "1.67", "11.67", false, "500.00"},
		{"base explícita 100 contra saldo 500", contaTeste("receber", "venda", "500", false), pol("2", "1", 0, "100"), "2026-11-11", "100", 10, "2.00", "0.33", "2.33", false, "100.00"},
		{"base negativa cai no saldo", contaTeste("receber", "venda", "500", false), pol("2", "1", 0, "100"), "2026-11-11", "-100", 10, "10.00", "1.67", "11.67", false, "500.00"},
		{"base maior que o saldo vale como informada", contaTeste("receber", "venda", "500", false), pol("2", "1", 0, "100"), "2026-11-11", "1000", 10, "20.00", "3.33", "23.33", false, "1000.00"},
		{"5 dias de atraso dentro da carência de 5: sem encargo", contaTeste("receber", "venda", "1000", false), pol("2", "1", 5, "100"), "2026-11-06", "0", 5, "0.00", "0.00", "0.00", false, "1000.00"},
		{"5 dias de atraso fora da carência de 4: multa inteira e juros dos 5 dias", contaTeste("receber", "venda", "1000", false), pol("2", "1", 4, "100"), "2026-11-06", "0", 5, "20.00", "1.67", "21.67", false, "1000.00"},
		{"no vencimento: sem encargo", contaTeste("receber", "venda", "1000", false), pol("2", "1", 0, "100"), "2026-11-01", "0", 0, "0.00", "0.00", "0.00", false, "1000.00"},
		{"antes do vencimento: atraso zero, não negativo", contaTeste("receber", "venda", "1000", false), pol("2", "1", 0, "100"), "2026-10-20", "0", 0, "0.00", "0.00", "0.00", false, "1000.00"},
		{"teto aplicado: juros limitados a 50% do valor", contaTeste("receber", "venda", "1000", false), pol("2", "10", 0, "50"), "2027-10-01", "0", 334, "20.00", "500.00", "520.00", true, "1000.00"},
		{"teto zero: só a multa", contaTeste("receber", "venda", "1000", false), pol("2", "1", 0, "0"), "2026-11-11", "0", 10, "20.00", "0.00", "20.00", true, "1000.00"},
		{"origem de venda e de outros tipos cobram igual", contaTeste("receber", "manual", "100", false), pol("1", "0", 0, "100"), "2026-11-02", "0", 1, "1.00", "0.00", "1.00", false, "100.00"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			pago, err := time.ParseInLocation(time.DateOnly, c.pago, br.Fuso)
			if err != nil {
				t.Fatal(err)
			}
			e := encargosDe(c.c, c.p, pago, d(c.base))
			if !e.Aplicavel || e.Motivo != "" {
				t.Fatalf("aplicavel=%v motivo=%q; esperava aplicável", e.Aplicavel, e.Motivo)
			}
			if e.DiasAtraso != c.dias || e.Multa != c.multa || e.Juros != c.jur || e.Total != c.total || e.TetoAplicado != c.teto || e.Base != c.baseTexto {
				t.Fatalf("%+v; esperava dias=%d multa=%s juros=%s total=%s teto=%v base=%s", e, c.dias, c.multa, c.jur, c.total, c.teto, c.baseTexto)
			}
		})
	}
}

// A base explícita não ressuscita a conta sem saldo: o saldo da conta é que decide se cobra.
func TestEncargosDeBaseExplicitaNaoAbreContaSemSaldo(t *testing.T) {
	e := encargosDe(contaTeste("receber", "venda", "0", false), pol("2", "1", 0, "100"), diaFuso(2026, 11, 11, 10), d("100"))
	if e.Aplicavel || e.Motivo != motivoSemSaldo {
		t.Fatalf("aplicavel=%v motivo=%q", e.Aplicavel, e.Motivo)
	}
	if e.Base != "100.00" {
		t.Fatalf("a base informada continua à mostra: %s", e.Base)
	}
}

// O texto que a tela mostra: datas ISO, percentuais com 2 casas, carência e hora do dia sem efeito (só o dia conta).
func TestEncargosDeCamposDeTexto(t *testing.T) {
	e := encargosDe(contaTeste("receber", "venda", "1000", false), pol("2.5", "1", 3, "100"), diaFuso(2026, 11, 8, 23), d("0"))
	if e.Vencimento != "2026-11-01" || e.Data != "2026-11-08" || e.MultaPct != "2.50" || e.JurosMesPct != "1.00" || e.CarenciaDias != 3 {
		t.Fatalf("campos: %+v", e)
	}
	if e.DiasAtraso != 7 || e.Multa != "25.00" || e.Juros != "2.33" || e.Total != "27.33" {
		t.Fatalf("valores: %+v", e)
	}
}
