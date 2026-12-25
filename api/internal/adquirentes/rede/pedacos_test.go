package rede

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/platform/br"
)

// TEST-109: os pedaços pequenos da Rede que o arquivo real não exercita em todos os ramos.

func TestNumeroParcelaLeXXBarraXX(t *testing.T) {
	for _, c := range []struct {
		nome  string
		s     string
		vista bool
		quer  int
		erro  bool
	}{
		{"parcela 1 de 3", "01/03", false, 1, false},
		{"parcela 12 de 12", "12/12", false, 12, false},
		{"só o número da parcela", "3", false, 3, false},
		{"parcela de crédito à vista", "01/01", true, 1, false},
		{"em branco é parcela 1 só no crédito à vista", "", true, 1, false},
		{"em branco no parcelado recusa", "", false, 0, true},
		{"parcela 00 recusa, mesmo à vista", "00/03", true, 0, true},
		{"zero sem barra recusa", "0", true, 0, true},
		{"sem o número antes da barra recusa", "/03", true, 0, true},
		{"letra recusa", "ab/03", false, 0, true},
		{"espaço sozinho não é em branco (quem chama já tirou os espaços)", " ", true, 0, true},
		{"o total depois da barra não é lido", "02/xx", false, 2, false},
	} {
		got, err := numeroParcela(c.s, c.vista)
		if got != c.quer || (err != nil) != c.erro {
			t.Errorf("%s: numeroParcela(%q, %v) = %d, %v", c.nome, c.s, c.vista, got, err)
		}
	}
}

func TestPrevisaoParcelaDoRegistro014ODoRV(t *testing.T) {
	dia := func(a, m, d int) time.Time { return time.Date(a, time.Month(m), d, 0, 0, 0, 0, br.Local()) }
	// A data já chega lida (uma vez só, pelo Leitor): «00000000» e «01011001» são zero; a data inválida recusa o arquivo (TestEEVCDataDeCredito).
	resumo := rv{Credito: dia(2026, 11, 10)}
	ps := []parcRV{{Numero: 1, Credito: dia(2026, 11, 11)}, {Numero: 2, Credito: dia(2026, 12, 12)}, {Numero: 4}}

	for _, c := range []struct {
		nome string
		ps   []parcRV
		k    int
		quer time.Time
	}{
		{"parcela 1 com registro 014 usa a data dele, não a do RV", ps, 1, dia(2026, 11, 11)},
		{"parcela 2 com registro 014", ps, 2, dia(2026, 12, 12)},
		{"parcela 1 sem registro 014 usa a data do RV", nil, 1, dia(2026, 11, 10)},
		{"parcela 1 de lista sem ela usa a data do RV", []parcRV{{Numero: 2, Credito: dia(2026, 12, 12)}}, 1, dia(2026, 11, 10)},
		{"parcela 3 sem registro 014 fica sem data (só a 1ª herda a do RV)", ps, 3, time.Time{}},
		{"parcela 2 sem lista fica sem data", nil, 2, time.Time{}},
		{"registro 014 com «ainda não enviado» dá zero", ps, 4, time.Time{}},
	} {
		got := previsaoParcela(c.ps, c.k, resumo)
		if !got.Equal(c.quer) {
			t.Errorf("%s: previsaoParcela(.., %d) = %v, queria %v", c.nome, c.k, got, c.quer)
		}
	}
	// Registro 014 da parcela 1 com data ruim NÃO volta para a data do RV: achou o registro, vale o que ele diz (zero).
	if got := previsaoParcela([]parcRV{{Numero: 1}}, 1, resumo); !got.IsZero() {
		t.Errorf("014 da parcela 1 sem data não deveria cair na do RV: %v", got)
	}
	// RV sem data de crédito e sem 014: zero.
	if got := previsaoParcela(nil, 1, rv{}); !got.IsZero() {
		t.Errorf("RV sem data: %v", got)
	}
}

func TestJuntarLiquidacaoDaRede(t *testing.T) {
	d1 := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	m := map[string]adquirentes.Liquidacao{}
	base := adquirentes.Liquidacao{Grupo: "RV1", Numero: 1, Data: d1, PagamentoChave: "P1"}
	if err := adquirentes.JuntarLiquidacao(m, base, "Rede"); err != nil {
		t.Fatal(err)
	}
	if err := adquirentes.JuntarLiquidacao(m, base, "Rede"); err != nil || len(m) != 1 {
		t.Fatalf("repetição igual deveria passar: %v %+v", err, m)
	}
	outra := base
	outra.Data = d1.AddDate(0, 0, 1)
	if err := adquirentes.JuntarLiquidacao(m, outra, "Rede"); err == nil || !strings.Contains(err.Error(), "Rede") {
		t.Fatalf("data diferente deveria recusar: %v", err)
	}
	outra = base
	outra.Numero = 2
	outra.Data = d1.AddDate(0, 0, 1)
	if err := adquirentes.JuntarLiquidacao(m, outra, "Rede"); err != nil || len(m) != 2 {
		t.Fatalf("outra parcela do mesmo RV entra: %v %+v", err, m)
	}
}
