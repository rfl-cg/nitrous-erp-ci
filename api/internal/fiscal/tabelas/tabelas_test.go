package tabelas

import (
	"strings"
	"testing"
)

func TestTabelasOficiaisCarregadas(t *testing.T) {
	// Tabela de CFOP publicada em 04/09/2026: 619 códigos, 23 de transporte, 72 marcados indExcIBSCBS.
	transporte, exclusivos := 0, 0
	for i, c := range cfops() {
		if len(c.Codigo) != 4 || c.Descricao == "" || (i > 0 && cfops()[i-1].Codigo >= c.Codigo) {
			t.Fatalf("CFOP fora do formato ou da ordem: %+v", c.CFOP)
		}
		if c.Transporte {
			transporte++
		}
		if c.ExclusivoIBSCBS {
			exclusivos++
		}
	}
	if len(cfops()) != 619 || transporte != 23 || exclusivos != 72 {
		t.Fatalf("CFOP = %d (transporte %d, exclusivos %d)", len(cfops()), transporte, exclusivos)
	}
	if len(cests()) != 1043 {
		t.Fatalf("CEST = %d", len(cests()))
	}
	var semNCM []string
	for _, c := range cests() {
		if len(c.Codigo) != 7 || c.Descricao == "" {
			t.Fatalf("CEST fora do formato: %+v", c.CEST)
		}
		if len(c.NCMs) == 0 {
			semNCM = append(semNCM, c.Codigo)
		}
	}
	// Só os dois «não relacionados nos demais itens» (autopeças e porta a porta) vêm sem NCM.
	if strings.Join(semNCM, " ") != "0199900 2899900" {
		t.Fatalf("CEST sem NCM = %v", semNCM)
	}
}

func TestBuscarCFOP(t *testing.T) {
	if c, ok := PorCFOP("5353"); !ok || !c.Transporte {
		t.Fatalf("5353 = %+v %v", c, ok)
	}
	if _, ok := PorCFOP("5999"); ok {
		t.Fatal("5999 não está na tabela")
	}
	for _, c := range BuscarCFOP("5.10", FiltroCFOP{}, 0) {
		if !strings.HasPrefix(c.Codigo, "510") {
			t.Fatalf("busca por código trouxe %s", c.Codigo)
		}
	}
	// Sem acento nem caixa, pelas palavras em qualquer ordem.
	l := BuscarCFOP("DEVOLUCAO comercializacao", FiltroCFOP{Direcao: "saida"}, 100)
	if len(l) == 0 {
		t.Fatal("nada para devolução de comercialização")
	}
	for _, c := range l {
		if c.Codigo[0] < '5' {
			t.Fatalf("saída trouxe %s", c.Codigo)
		}
	}
	for _, c := range BuscarCFOP("", FiltroCFOP{Transporte: true}, 100) {
		if !c.Transporte {
			t.Fatalf("transporte trouxe %s", c.Codigo)
		}
	}
	if n := len(BuscarCFOP("", FiltroCFOP{}, 0)); n != LimitePadrao {
		t.Fatalf("limite padrão = %d", n)
	}
}

func TestBuscarCEST(t *testing.T) {
	l := BuscarCEST("22021000", "", 0)
	if len(l) == 0 {
		t.Fatal("refrigerante sem CEST")
	}
	for _, c := range l {
		if !strings.HasPrefix(c.Codigo, "03") && !strings.HasPrefix(c.Codigo, "17") && !strings.HasPrefix(c.Codigo, "28") {
			t.Fatalf("CEST inesperado para 22021000: %+v", c)
		}
	}
	// O prefixo mais específico vem primeiro.
	if len(l[0].NCMs) == 0 || !strings.HasPrefix(l[0].Codigo, "03") {
		t.Fatalf("primeiro = %+v", l[0])
	}
	if len(BuscarCEST("99999999", "", 0)) != 0 {
		t.Fatal("NCM sem CEST trouxe resultado")
	}
	if l := BuscarCEST("", "0100300", 0); len(l) != 1 || l[0].Codigo != "0100300" {
		t.Fatalf("busca por código = %+v", l)
	}
}

func TestBuscarCESTSemNCMNaTabela(t *testing.T) {
	codigos := func(l []CEST) (out []string) {
		for _, c := range l {
			out = append(out, c.Codigo)
		}
		return out
	}
	// Achável pelo código, com ou sem NCM informado.
	for _, ncm := range []string{"", "87089990", "22021000"} {
		if l := codigos(BuscarCEST(ncm, "01.999.00", 0)); len(l) != 1 || l[0] != "0199900" {
			t.Fatalf("01.999.00 com NCM %q = %v", ncm, l)
		}
		if l := codigos(BuscarCEST(ncm, "2899900", 0)); len(l) != 1 || l[0] != "2899900" {
			t.Fatalf("28.999.00 com NCM %q = %v", ncm, l)
		}
	}
	// Só com o NCM: o do segmento entra ao fim, depois dos ligados ao NCM; o de outro segmento não.
	l := codigos(BuscarCEST("87083090", "", LimiteMaximo))
	if len(l) < 2 || l[len(l)-1] != "0199900" {
		t.Fatalf("NCM de autopeça = %v", l)
	}
	// Com termo, um código que o convênio não liga ao NCM continua achável, depois dos do NCM.
	if l := codigos(BuscarCEST("22021000", "0100300", 0)); len(l) != 1 || l[0] != "0100300" {
		t.Fatalf("código fora do NCM = %v", l)
	}
	if l := BuscarCEST("22021000", "agua", LimiteMaximo); len(l) == 0 || !strings.HasPrefix(l[0].Codigo, "03") {
		t.Fatalf("os do NCM vêm primeiro: %v", codigos(l))
	}
}
