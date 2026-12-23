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
	if len(cests()) != 1042 {
		t.Fatalf("CEST = %d", len(cests()))
	}
	for _, c := range cests() {
		if len(c.Codigo) != 7 || len(c.NCMs) == 0 || c.Descricao == "" {
			t.Fatalf("CEST fora do formato: %+v", c.CEST)
		}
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
