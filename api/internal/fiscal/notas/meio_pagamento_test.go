package notas

import (
	"slices"
	"testing"
)

// X-29 (NT 2025.001 v1.03): tPag 91 (pagamento posterior) é meio válido e tem rótulo no DANFE.
func TestMeioPagamento91(t *testing.T) {
	for _, m := range []struct {
		meio, rotulo string
		valido       bool
	}{{"17", "Pix", true}, {"90", "Sem pagamento", true}, {"91", "Pagamento posterior", true}, {"92", "", false}} {
		if got := slices.Contains(meiosValidos, m.meio); got != m.valido {
			t.Errorf("meio %s: válido = %v, esperado %v", m.meio, got, m.valido)
		}
		if nomeMeio[m.meio] != m.rotulo {
			t.Errorf("meio %s: rótulo %q, esperado %q", m.meio, nomeMeio[m.meio], m.rotulo)
		}
	}
}

// TEST-128: o tPag sai do tipo da forma de pagamento (os tipos são os do CHECK de `formas_pagamento`, migration 0008).
func TestMeioDaFormaPorTipo(t *testing.T) {
	for _, c := range []struct{ tipo, quer string }{
		{"dinheiro", "01"}, {"cheque", "02"}, {"cartao_credito", "03"}, {"cartao_debito", "04"},
		{"boleto", "15"}, {"pix", "17"}, {"transferencia", "18"},
		{"outro", "99"}, {"", "99"}, {"crediario", "99"}, {"PIX", "99"}, // o tipo é gravado em minúsculas
	} {
		got := meioDaForma(c.tipo)
		if got != c.quer {
			t.Errorf("meioDaForma(%q) = %q, esperado %q", c.tipo, got, c.quer)
		}
		// todo meio devolvido é aceito pela nota e tem rótulo no DANFE
		if !slices.Contains(meiosValidos, got) || nomeMeio[got] == "" {
			t.Errorf("meioDaForma(%q) = %q: meio sem validação ou sem rótulo", c.tipo, got)
		}
	}
}

// Defeito conhecido (TEST-128; ver PENDENCIAS.md): a forma `vale` é o vale-compra (crédito na loja, de devolução ou avulso) e sai
// como 12, «Vale presente». O Informe Técnico 2024.002 (tabela de meios de pagamento, produção em 01/07/2024) criou o 21,
// «Crédito em Loja», para valor pago antes e devolução de mercadoria. Certo seria "21" (que falta em `meiosValidos` e em
// `nomeMeio`, e a volta em `modalidadeDoMeio`).
func TestDefeitoConhecidoValeCompraSaiComoValePresente(t *testing.T) {
	if got := meioDaForma("vale"); got != "12" || nomeMeio[got] != "Vale presente" {
		t.Errorf("meioDaForma(\"vale\") = %q (%q), o defeito dava 12 (Vale presente)", got, nomeMeio[got])
	}
}
