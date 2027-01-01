package notasservico

import (
	"strings"
	"testing"

	"nitrous/api/internal/fiscal/nfse"
)

func temTexto(ss []string, parte string) bool {
	for _, s := range ss {
		if strings.Contains(s, parte) {
			return true
		}
	}
	return false
}

// A tabela do tpRetPisCofins (0 a 9 do XSD) diz o que a empresa retém: PIS, COFINS e CSLL separadamente.
func TestRetidosPisCofinsCsllTabela(t *testing.T) {
	casos := []struct {
		cod               int
		pis, cofins, csll bool
		ok                bool
	}{
		{0, false, false, false, true}, {1, true, true, false, true}, {2, false, false, false, true}, {3, true, true, true, true},
		{4, true, true, false, true}, {5, true, false, false, true}, {6, false, true, false, true}, {7, false, true, true, true},
		{8, false, false, true, true}, {9, true, false, true, true}, {10, false, false, false, false}, {-1, false, false, false, false},
	}
	for _, c := range casos {
		pis, cofins, csll, ok := retidosPisCofinsCsll(c.cod)
		if pis != c.pis || cofins != c.cofins || csll != c.csll || ok != c.ok {
			t.Errorf("código %d: pis=%v cofins=%v csll=%v ok=%v", c.cod, pis, cofins, csll, ok)
		}
	}
}

func lidaBase() *nfse.Lida {
	return &nfse.Lida{VServ: "1000.00", TpRetISSQN: 1, VPis: "6.50", VCofins: "30.00", VRetCSLL: "10.00"}
}

// Com o valor do CSLL no XML ele desconta sempre; PIS e COFINS descontam só no que o código manda reter.
func TestQuadroRetencoesPorCodigo(t *testing.T) {
	for cod, esperado := range map[int]string{0: "990.00", 1: "953.50", 2: "990.00", 3: "953.50", 4: "953.50", 5: "983.50", 6: "960.00", 7: "960.00", 8: "990.00", 9: "983.50"} {
		l := lidaBase()
		l.TpRetPisCofins = cod
		q := quadroRetencoes(l)
		if q.pagar.StringFixed(2) != esperado {
			t.Errorf("código %d: a pagar %s, esperava %s", cod, q.pagar.StringFixed(2), esperado)
		}
		if len(q.confirmacoes) != 0 {
			t.Errorf("código %d: não deveria pedir confirmação: %v", cod, q.confirmacoes)
		}
	}
}

// «CSLL retido» (3, 7, 8, 9) sem vRetCSLL: avisa e exige confirmação; nos outros códigos não há o que confirmar.
func TestQuadroCSLLRetidoSemValor(t *testing.T) {
	for cod := 0; cod <= 9; cod++ {
		l := lidaBase()
		l.VRetCSLL = ""
		l.TpRetPisCofins = cod
		q := quadroRetencoes(l)
		quer := cod == 3 || cod == 7 || cod == 8 || cod == 9
		if got := temTexto(q.confirmacoes, "CSLL"); got != quer {
			t.Errorf("código %d: confirmação de CSLL = %v, esperava %v (%v)", cod, got, quer, q.confirmacoes)
		}
	}
	// PIS retido (5) sem valor também pede confirmação
	l := lidaBase()
	l.VPis, l.TpRetPisCofins = "", 5
	if q := quadroRetencoes(l); !temTexto(q.confirmacoes, "PIS") {
		t.Errorf("PIS retido sem valor: %v", q.confirmacoes)
	}
	// código fora da tabela: aviso, PIS e COFINS não retidos
	l = lidaBase()
	l.TpRetPisCofins = 12
	if q := quadroRetencoes(l); !temTexto(q.avisos, "fora da tabela") || q.pagar.StringFixed(2) != "990.00" {
		t.Errorf("código fora da tabela: %+v", q)
	}
}

func TestQuadroValorLiquidoDoXML(t *testing.T) {
	// vLiq coerente com o cálculo (ISS retido 20 + IRRF 15 + INSS 110): sem confirmação
	l := &nfse.Lida{VServ: "1000.00", TpRetISSQN: 2, VISS: "20.00", VRetIRRF: "15.00", VRetCP: "110.00", VLiq: "855.00"}
	q := quadroRetencoes(l)
	if q.pagar.StringFixed(2) != "855.00" || len(q.confirmacoes) != 0 {
		t.Fatalf("coerente: %+v", q)
	}
	// vLiq diferente do cálculo por mais de R$ 0,01: vale o do XML, mas só com confirmação
	l.VLiq = "870.00"
	q = quadroRetencoes(l)
	if q.pagar.StringFixed(2) != "870.00" || !temTexto(q.confirmacoes, "difere do cálculo") {
		t.Fatalf("divergente: %+v", q)
	}
	// R$ 0,01 de diferença não incomoda
	l.VLiq = "855.01"
	if q = quadroRetencoes(l); len(q.confirmacoes) != 0 {
		t.Fatalf("0,01: %v", q.confirmacoes)
	}
	// sem vLiq: o cálculo
	l.VLiq = ""
	if q = quadroRetencoes(l); q.pagar.StringFixed(2) != "855.00" {
		t.Fatalf("sem vLiq: %s", q.pagar)
	}
}

func TestQuadroDescontoCondicionadoEISS(t *testing.T) {
	l := &nfse.Lida{VServ: "1000.00", VDescCond: "50.00", VDescIncond: "10.00", TpRetISSQN: 1, VLiq: "940.00"}
	q := quadroRetencoes(l)
	if q.pagar.StringFixed(2) != "940.00" || !temTexto(q.confirmacoes, "desconto condicionado") {
		t.Fatalf("desconto condicionado: %+v", q)
	}
	// ISS retido pelo tomador sem o valor do ISS: aviso (L4), sem confirmação
	l = &nfse.Lida{VServ: "500.00", TpRetISSQN: 2}
	q = quadroRetencoes(l)
	if !temTexto(q.avisos, "não informa o valor do ISS") || len(q.confirmacoes) != 0 || q.pagar.StringFixed(2) != "500.00" {
		t.Fatalf("ISS retido sem valor: %+v", q)
	}
	// ISS retido pelo intermediário não é da empresa: aparece, não desconta
	l = &nfse.Lida{VServ: "500.00", TpRetISSQN: 3, VISS: "25.00"}
	q = quadroRetencoes(l)
	if q.pagar.StringFixed(2) != "500.00" || q.retido.StringFixed(2) != "0.00" {
		t.Fatalf("ISS do intermediário: %+v", q)
	}
}

// O prestador pode ser CNPJ numérico, CNPJ alfanumérico (IN RFB 2.229/2024) ou CPF; NIF e sem documento ficam vazios.
func TestDocumentoPrestador(t *testing.T) {
	casos := []struct {
		p    nfse.Pessoa
		quer string
	}{
		{nfse.Pessoa{CNPJ: "22333444000181"}, "22333444000181"},
		{nfse.Pessoa{CNPJ: "12.abc.345/01de-35"}, "12ABC34501DE35"},
		{nfse.Pessoa{CPF: "123.456.789-09"}, "12345678909"},
		{nfse.Pessoa{NIF: "PT123456789"}, ""},
		{nfse.Pessoa{}, ""},
	}
	for _, c := range casos {
		if got := documentoPrestador(&nfse.Lida{Prestador: c.p}); got != c.quer {
			t.Errorf("%+v: %q, esperava %q", c.p, got, c.quer)
		}
	}
}
