package fiscal

import (
	"strings"
	"testing"
)

func vinculoOK() PagamentoVinculado {
	return PagamentoVinculado{NPag: 1, IDTransacao: "E12345678202612011200abcdef12345", Meio: "17", CNPJReceb: "11222333000181", CNPJBasePSP: "00416968"}
}

func TestValidarVinculosPagamento(t *testing.T) {
	if e := ValidarVinculosPagamento(nil); len(e) != 0 {
		t.Fatalf("nota sem vínculo deve passar: %v", e)
	}
	if e := ValidarVinculosPagamento([]PagamentoVinculado{vinculoOK()}); len(e) != 0 {
		t.Fatalf("vínculo válido reprovado: %v", e)
	}
	casos := []struct {
		nome string
		mut  func(*PagamentoVinculado)
		cod  string
	}{
		{"meio de cartão", func(v *PagamentoVinculado) { v.Meio = "03" }, "1273"},
		{"meio inexistente", func(v *PagamentoVinculado) { v.Meio = "99" }, "1273"},
		{"meio vazio", func(v *PagamentoVinculado) { v.Meio = "" }, "1273"},
		{"cnpj com dv errado", func(v *PagamentoVinculado) { v.CNPJReceb = "11222333000182" }, "1274"},
		{"cnpj curto", func(v *PagamentoVinculado) { v.CNPJReceb = "1122233300018" }, "1274"},
		{"cnpj com pontuação", func(v *PagamentoVinculado) { v.CNPJReceb = "11.222.333/0001-81" }, "1274"},
		{"cnpj repetido", func(v *PagamentoVinculado) { v.CNPJReceb = "00000000000000" }, "1274"},
		{"base do psp curta", func(v *PagamentoVinculado) { v.CNPJBasePSP = "0041696" }, "YC07"},
		{"id curto", func(v *PagamentoVinculado) { v.IDTransacao = "a" }, "idTransacao"},
		{"id longo", func(v *PagamentoVinculado) { v.IDTransacao = strings.Repeat("x", 36) }, "idTransacao"},
		{"id com espaço na ponta", func(v *PagamentoVinculado) { v.IDTransacao = "abc " }, "idTransacao"},
		{"npag zero", func(v *PagamentoVinculado) { v.NPag = 0 }, "nPag"},
		{"npag acima de 990", func(v *PagamentoVinculado) { v.NPag = 991 }, "nPag"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			v := vinculoOK()
			c.mut(&v)
			e := strings.Join(ValidarVinculosPagamento([]PagamentoVinculado{v}), "|")
			if !strings.Contains(e, c.cod) {
				t.Fatalf("esperava %q em %q", c.cod, e)
			}
		})
	}
	a, b := vinculoOK(), vinculoOK()
	if e := strings.Join(ValidarVinculosPagamento([]PagamentoVinculado{a, b}), "|"); !strings.Contains(e, "YC03-10") || !strings.Contains(e, "YC04-20") {
		t.Fatalf("duplicidade de nPag e idTransacao deve dar 215: %q", e)
	}
	b.NPag, b.IDTransacao = 2, "outra-transacao-02"
	if e := ValidarVinculosPagamento([]PagamentoVinculado{a, b}); len(e) != 0 {
		t.Fatalf("duas transações distintas reprovadas: %v", e)
	}
	muitos := make([]PagamentoVinculado, 100)
	for i := range muitos {
		muitos[i] = vinculoOK()
		muitos[i].NPag, muitos[i].IDTransacao = i+1, "tx-"+strings.Repeat("a", 5)+string(rune('A'+i/26))+string(rune('a'+i%26))
	}
	if e := strings.Join(ValidarVinculosPagamento(muitos), "|"); !strings.Contains(e, "99") {
		t.Fatalf("mais de 99 transações deve ser recusado: %q", e)
	}
}

// O vínculo entra em ValidarNota (antes de assinar), sem mexer nos pagamentos YA.
func TestValidarNotaConfereVinculoPagamento(t *testing.T) {
	n := notaValida()
	n.VinculosPagamento = []PagamentoVinculado{{NPag: 1, IDTransacao: "tx1", Meio: "03", CNPJReceb: "11222333000181", CNPJBasePSP: "00416968"}}
	err := ValidarNota(n)
	if err == nil || !strings.Contains(err.Error(), "1273") {
		t.Fatalf("esperava 1273, veio %v", err)
	}
	n.VinculosPagamento[0].Meio = "17"
	if err = ValidarNota(n); err != nil {
		t.Fatalf("nota com vínculo válido reprovada: %v", err)
	}
}
