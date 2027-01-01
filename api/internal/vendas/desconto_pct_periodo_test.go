package vendas

import (
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

// TEST-111: o percentual de desconto do pedido (vai para o limite de desconto do funcionário) e o período de um fechamento de comissão.

func itemDescontoTeste(qtd, unit, subtotal string) PedidoItem {
	return PedidoItem{Quantidade: qtd, ValorUnit: unit, Subtotal: subtotal}
}

func TestDescontoPctBrutoZeroDevolveZero(t *testing.T) {
	casos := map[string]Pedido{
		"sem itens":        {DescontoValor: "10.00"},
		"valor zero":       {Itens: []PedidoItem{itemDescontoTeste("1", "0", "0")}, DescontoValor: "10.00"},
		"quantidade zero":  {Itens: []PedidoItem{itemDescontoTeste("0", "50.00", "0")}},
		"texto que não lê": {Itens: []PedidoItem{itemDescontoTeste("x", "y", "z")}},
		"campos vazios":    {Itens: []PedidoItem{{}}},
		"todas sem bruto":  {Itens: []PedidoItem{itemDescontoTeste("0", "10.00", "0"), itemDescontoTeste("2", "0", "0")}},
	}
	for nome, p := range casos {
		if got := descontoPct(p); !got.IsZero() {
			t.Errorf("%s: descontoPct = %s, queria 0", nome, got)
		}
	}
}

func TestDescontoPctSemDescontoNenhum(t *testing.T) {
	p := Pedido{Itens: []PedidoItem{itemDescontoTeste("2", "50.00", "100.00")}, DescontoValor: "0.00"}
	if got := descontoPct(p); !got.IsZero() {
		t.Fatalf("descontoPct = %s, queria 0", got)
	}
}

func TestDescontoPctSoDescontoGeral(t *testing.T) {
	// Bruto 200,00 (2 × 100,00), sem desconto de linha, desconto geral de 30,00: 15 %.
	p := Pedido{Itens: []PedidoItem{itemDescontoTeste("2", "100.00", "200.00")}, DescontoValor: "30.00"}
	if got := descontoPct(p); !got.Equal(decimal.RequireFromString("15")) {
		t.Fatalf("descontoPct = %s, queria 15", got)
	}
}

func TestDescontoPctSoDescontoDeLinha(t *testing.T) {
	// 2 × 50,00 = 100,00 de bruto, a linha custa 90,00: 10 %.
	p := Pedido{Itens: []PedidoItem{itemDescontoTeste("2", "50.00", "90.00")}}
	if got := descontoPct(p); !got.Equal(decimal.RequireFromString("10")) {
		t.Fatalf("descontoPct = %s, queria 10", got)
	}
}

func TestDescontoPctLinhaMaisGeral(t *testing.T) {
	// Duas linhas: 100,00 → 90,00 (10,00 de desconto) e 100,00 sem desconto; geral de 5,00. Bruto 200,00: (10 + 5) / 200 = 7,5 %.
	p := Pedido{Itens: []PedidoItem{itemDescontoTeste("1", "100.00", "90.00"), itemDescontoTeste("1", "100.00", "100.00")}, DescontoValor: "5.00"}
	if got := descontoPct(p); !got.Equal(decimal.RequireFromString("7.5")) {
		t.Fatalf("descontoPct = %s, queria 7.5", got)
	}
}

func TestDescontoPctArredondaADuasCasas(t *testing.T) {
	casos := []struct{ bruto, geral, quer string }{
		{"300.00", "10.00", "3.33"},   // 3,3333…
		{"300.00", "200.00", "66.67"}, // 66,6666…
		{"8.00", "0.01", "0.13"},      // 0,125 sobe (meio para cima)
		{"3.00", "0.01", "0.33"},      // 0,3333…
	}
	for _, c := range casos {
		p := Pedido{Itens: []PedidoItem{itemDescontoTeste("1", c.bruto, c.bruto)}, DescontoValor: c.geral}
		if got := descontoPct(p); !got.Equal(decimal.RequireFromString(c.quer)) {
			t.Errorf("bruto %s geral %s: descontoPct = %s, queria %s", c.bruto, c.geral, got, c.quer)
		}
	}
}

func TestDescontoPctQuantidadeFracionada(t *testing.T) {
	// 0,5 kg a 40,00 = 20,00 de bruto; subtotal 18,00 → 10 %.
	p := Pedido{Itens: []PedidoItem{itemDescontoTeste("0.500", "40.00", "18.00")}}
	if got := descontoPct(p); !got.Equal(decimal.RequireFromString("10")) {
		t.Fatalf("descontoPct = %s, queria 10", got)
	}
}

func TestDescontoPctAceitaVirgula(t *testing.T) {
	p := Pedido{Itens: []PedidoItem{itemDescontoTeste("1", "100,00", "100,00")}, DescontoValor: "12,50"}
	if got := descontoPct(p); !got.Equal(decimal.RequireFromString("12.5")) {
		t.Fatalf("descontoPct = %s, queria 12.5", got)
	}
}

func TestDefeitoConhecidoDescontoPctSubtotalVazioContaComoDescontoTotal(t *testing.T) {
	// Pinado: subtotal que não lê (vazio) vira 0 e a linha inteira conta como desconto (100 %). Os pedidos gravados sempre trazem o subtotal.
	p := Pedido{Itens: []PedidoItem{itemDescontoTeste("1", "100.00", "")}}
	if got := descontoPct(p); !got.Equal(decimal.NewFromInt(100)) {
		t.Fatalf("descontoPct = %s, fixava 100", got)
	}
}

func TestDefeitoConhecidoDescontoPctPassaDeCemComAcrescimoNegativo(t *testing.T) {
	// Pinado: desconto geral negativo (acréscimo) dá percentual negativo; desconto geral maior que o bruto passa de 100. Não há limite no cálculo.
	acrescimo := Pedido{Itens: []PedidoItem{itemDescontoTeste("1", "100.00", "100.00")}, DescontoValor: "-10.00"}
	if got := descontoPct(acrescimo); !got.Equal(decimal.RequireFromString("-10")) {
		t.Fatalf("acréscimo: descontoPct = %s, fixava -10", got)
	}
	demais := Pedido{Itens: []PedidoItem{itemDescontoTeste("1", "100.00", "100.00")}, DescontoValor: "150.00"}
	if got := descontoPct(demais); !got.Equal(decimal.RequireFromString("150")) {
		t.Fatalf("desconto maior que o bruto: descontoPct = %s, fixava 150", got)
	}
}

func TestPeriodoFechamentoValido(t *testing.T) {
	f := apperr.Fields{}
	d, a := periodoFechamento(f, "2026-01-01", "2026-01-31")
	if f.Err() != nil {
		t.Fatalf("erro inesperado: %v", f)
	}
	if d.Format("2006-01-02") != "2026-01-01" || a.Format("2006-01-02") != "2026-01-31" {
		t.Fatalf("período = %s a %s", d, a)
	}
}

func TestPeriodoFechamentoUmDiaSo(t *testing.T) {
	f := apperr.Fields{}
	d, a := periodoFechamento(f, "2026-03-15", "2026-03-15")
	if f.Err() != nil || !d.Equal(a) {
		t.Fatalf("um dia só vale: %v %s %s", f, d, a)
	}
}

func TestPeriodoFechamentoDatasInvertidas(t *testing.T) {
	f := apperr.Fields{}
	d, a := periodoFechamento(f, "2026-02-10", "2026-02-09")
	if f["ate"] != "A data final não pode ser anterior à inicial." {
		t.Fatalf("erros = %v", f)
	}
	if len(f) != 1 {
		t.Fatalf("só o campo «ate» reclama: %v", f)
	}
	// As datas voltam como vieram, mesmo com erro: quem chama olha o f.Err().
	if d.Format("2006-01-02") != "2026-02-10" || a.Format("2006-01-02") != "2026-02-09" {
		t.Fatalf("período = %s a %s", d, a)
	}
}

func TestPeriodoFechamentoDatasVaziasOuInvalidas(t *testing.T) {
	casos := []struct{ nome, de, ate, campo string }{
		{"as duas vazias", "", "", "de"},
		{"inicial vazia", "", "2026-01-31", "de"},
		{"final vazia", "2026-01-01", "", "ate"},
		{"só espaços", "  ", "2026-01-31", "de"},
		{"inicial inválida", "31/01/2026", "2026-01-31", "de"},
		{"mês 13", "2026-01-01", "2026-13-01", "ate"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := apperr.Fields{}
			d, a := periodoFechamento(f, c.de, c.ate)
			if f[c.campo] == "" {
				t.Fatalf("queria erro em %q: %v", c.campo, f)
			}
			if !d.IsZero() || !a.IsZero() {
				t.Fatalf("com data que não lê, as duas voltam zeradas: %s %s", d, a)
			}
		})
	}
	f := apperr.Fields{}
	periodoFechamento(f, "", "")
	if f["de"] != "Informe a data." || f["ate"] != "Informe a data." {
		t.Fatalf("as duas vazias reclamam as duas: %v", f)
	}
}

func TestPeriodoFechamentoMaisDeUmAnoEPermitido(t *testing.T) {
	// A regra do arquivo não limita o tamanho do período: dois anos passam.
	f := apperr.Fields{}
	d, a := periodoFechamento(f, "2020-01-01", "2022-12-31")
	if f.Err() != nil {
		t.Fatalf("erro inesperado: %v", f)
	}
	if d.Format("2006-01-02") != "2020-01-01" || a.Format("2006-01-02") != "2022-12-31" {
		t.Fatalf("período = %s a %s", d, a)
	}
}

func TestPeriodoFechamentoNaoFechaOFuturo(t *testing.T) {
	// Data bem à frente de qualquer relógio: sem depender do dia de hoje.
	f := apperr.Fields{}
	periodoFechamento(f, "2026-01-01", "2999-12-31")
	if f["ate"] != "É possível fechar apenas períodos até hoje." {
		t.Fatalf("erros = %v", f)
	}
}

func TestPeriodoFechamentoInicioNoFuturoReclamaSoDoFim(t *testing.T) {
	// Pinado: «de» no futuro não tem regra própria; como «ate» não pode ser anterior e nem passar de hoje, o erro vem sempre do «ate».
	f := apperr.Fields{}
	periodoFechamento(f, "2999-01-01", "2999-01-31")
	if f["ate"] != "É possível fechar apenas períodos até hoje." || f["de"] != "" {
		t.Fatalf("erros = %v", f)
	}
}

func TestPeriodoFechamentoInvertidoNoFuturoReclamaDasDuasRegrasNoMesmoCampo(t *testing.T) {
	// Fields.Add guarda só a primeira mensagem de cada campo: a de «anterior à inicial» vence a de «até hoje».
	f := apperr.Fields{}
	periodoFechamento(f, "2999-02-10", "2999-02-09")
	if f["ate"] != "A data final não pode ser anterior à inicial." {
		t.Fatalf("erros = %v", f)
	}
}
