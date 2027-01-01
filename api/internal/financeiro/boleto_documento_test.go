package financeiro

import (
	"testing"

	"nitrous/api/internal/financeiro/cnab"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

// TestConferirPagador (ROB-134): CPF e CNPJ numérico passam; o CNPJ com letras é recusado, mesmo quando os números que
// sobram dele formam um CPF válido. A mesma conferência tira o devedor do Pix.
func TestConferirPagador(t *testing.T) {
	const alfa = "12AHD345000198" // 3 letras
	if !br.ValidCNPJ(alfa) || !br.ValidCPF(br.Digits(alfa)) {
		t.Fatal("o exemplo precisa ser um CNPJ válido cujos números formam um CPF válido")
	}
	invalido := "O cliente Cliente Teste precisa de CPF ou CNPJ válido para receber boleto."
	for doc, quer := range map[string]string{
		br.Doc("529.982.247-25"):     "",
		br.Doc("11.222.333/0001-81"): "",
		br.Doc("12.AHD.345/0001-98"): msgClienteComLetras,
		br.Doc("12.ABC.345/01DE-35"): msgClienteComLetras,
		br.Doc("12.AHD.345/0001-99"): invalido,
		"":                           invalido,
	} {
		err := conferirPagador(cnab.Pagador{Nome: "Cliente Teste", Documento: doc})
		got := ""
		if e, ok := apperr.As(err); ok {
			got = e.Msg
		}
		if got != quer || (quer == "") != (err == nil) {
			t.Errorf("%q: %q (%v), quer %q", doc, got, err, quer)
		}
	}
}
