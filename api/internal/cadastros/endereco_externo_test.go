package cadastros

import (
	"strings"
	"testing"
	"unicode/utf8"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/texto"
)

// TestAjustarEnderecoExterno (SEG-35): o endereço que vem de fora (marketplace, XML de NF-e) é cortado no teto de cada campo, em
// caracteres, e o resultado cabe no que o validar confere; o que já cabia fica igual.
func TestAjustarEnderecoExterno(t *testing.T) {
	e := AjustarEnderecoExterno(Endereco{CEP: "01310100", UF: "SP", Principal: true,
		Logradouro: strings.Repeat("é", 300), Numero: strings.Repeat("9", 60), Complemento: strings.Repeat("c", 100),
		Bairro: strings.Repeat("b", 121), Cidade: strings.Repeat("ç", 500)})
	quer := map[string]int{"logradouro": texto.MaxEndereco, "numero": texto.MaxNumeroEndereco, "complemento": texto.MaxComplemento,
		"bairro": texto.MaxEndereco, "cidade": texto.MaxEndereco}
	got := map[string]string{"logradouro": e.Logradouro, "numero": e.Numero, "complemento": e.Complemento, "bairro": e.Bairro, "cidade": e.Cidade}
	for campo, n := range quer {
		if c := utf8.RuneCountInString(got[campo]); c != n {
			t.Errorf("%s tem %d caracteres, quer %d", campo, c, n)
		}
		if !texto.Cabe(apperr.Fields{}, campo, got[campo], n, "O campo") {
			t.Errorf("%s ainda não cabe no teto", campo)
		}
	}
	if e.CEP != "01310100" || e.UF != "SP" || !e.Principal {
		t.Errorf("CEP, UF e Principal não mudam: %+v", e)
	}

	curto := Endereco{Logradouro: "Rua A", Numero: "S/N", Complemento: "Sala 2", Bairro: "Centro", Cidade: "Recife"}
	if AjustarEnderecoExterno(curto) != curto {
		t.Errorf("endereço que cabe não pode mudar")
	}
}
