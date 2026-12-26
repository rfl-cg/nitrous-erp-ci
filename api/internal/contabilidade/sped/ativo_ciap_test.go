package sped

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// CT-10: o aviso do ativo só manda apropriar quando há o que apropriar. Loja do Simples Nacional não se credita (LC 123/2006, art. 23)
// e, sem ICMS destacado na nota, o aviso manda conferir a ICMS-ST retida antes, que ainda pode dar crédito.
func TestAvisoDoAtivoSemCreditoNenhum(t *testing.T) {
	cem, zero := decimal.RequireFromString("18"), decimal.Zero
	for _, k := range []struct {
		caso      string
		crt       int
		icms, st  decimal.Decimal
		tem, nega []string
	}{
		{"regime normal", 3, cem, zero, []string{"R$ 18,00", "1/48"}, []string{"nada a apropriar"}},
		{"Simples Nacional", 1, cem, zero, []string{"Simples Nacional não se credita", "nada a apropriar"}, []string{"1/48", "R$"}},
		{"fornecedor sem ICMS destacado", 3, zero, zero, []string{"não destacam ICMS", "ICMS-ST retido antes", "confira com o contador"}, []string{"1/48", "R$ 0,00", "nada a apropriar"}},
		{"só ICMS-ST", 3, zero, cem, []string{"não destacam ICMS próprio", "ICMS-ST", "R$ 18,00"}, []string{"R$ 0,00", "nada a apropriar"}},
	} {
		out := validarBlocosForaDoArquivo(Entrada{Estab: Estabelecimento{CRT: k.crt}, Docs: []Documento{{Sit: "00", Oper: "0",
			Itens: []ItemDoc{{Ativo: true, CFOP: "1551", ICMSSemCredito: k.icms, VlST: k.st}}}}})
		if len(out) != 1 || out[0].Codigo != "ativo_ciap" {
			t.Fatalf("%s: avisos %+v", k.caso, out)
		}
		for _, s := range k.tem {
			if !strings.Contains(out[0].Texto, s) {
				t.Errorf("%s: falta %q em %q", k.caso, s, out[0].Texto)
			}
		}
		for _, s := range k.nega {
			if strings.Contains(out[0].Texto, s) {
				t.Errorf("%s: sobra %q em %q", k.caso, s, out[0].Texto)
			}
		}
	}
}
