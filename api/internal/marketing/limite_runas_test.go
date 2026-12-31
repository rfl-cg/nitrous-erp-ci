package marketing

import (
	"strings"
	"testing"
)

// TestLimitesDeTextoDoMarketingContamCaracteres: o texto do bloco (10 000), o texto alternativo (250) e o detalhe do consentimento
// (500) contam caracteres, não bytes (ROB-118): o máximo acentuado cabe e +1 é recusado.
func TestLimitesDeTextoDoMarketingContamCaracteres(t *testing.T) {
	campanha := func(b BlocoCampanhaMarketing) error {
		return validarCampanha(&SalvarCampanhaMarketing{Nome: "Campanha", CondicoesPublicoMarketing: CondicoesPublicoMarketing{Combinar: "e"}, Blocos: []BlocoCampanhaMarketing{b}})
	}
	for _, c := range []struct {
		nome  string
		bloco BlocoCampanhaMarketing
		ok    bool
	}{
		{"texto acentuado no limite", BlocoCampanhaMarketing{Tipo: "texto", Texto: strings.Repeat("ç", 10000)}, true},
		{"texto acentuado +1", BlocoCampanhaMarketing{Tipo: "texto", Texto: strings.Repeat("ç", 10001)}, false},
		{"texto ASCII +1", BlocoCampanhaMarketing{Tipo: "texto", Texto: strings.Repeat("c", 10001)}, false},
		{"alt acentuado no limite", BlocoCampanhaMarketing{Tipo: "imagem", Alt: strings.Repeat("ç", 250)}, true},
		{"alt acentuado +1", BlocoCampanhaMarketing{Tipo: "imagem", Alt: strings.Repeat("ç", 251)}, false},
		{"alt ASCII +1", BlocoCampanhaMarketing{Tipo: "imagem", Alt: strings.Repeat("c", 251)}, false},
	} {
		if err := campanha(c.bloco); (err == nil) != c.ok {
			t.Errorf("%s: erro = %v, quer ok = %v", c.nome, err, c.ok)
		}
	}
	for _, c := range []struct {
		nome    string
		detalhe string
		invalid bool
	}{
		{"detalhe acentuado no limite", strings.Repeat("ó", 500), false},
		{"detalhe acentuado +1", strings.Repeat("ó", 501), true},
		{"detalhe ASCII no limite", strings.Repeat("o", 500), false},
		{"detalhe ASCII +1", strings.Repeat("o", 501), true},
	} {
		if got := detalheConsentimentoInvalido(AlterarConsentimentoEmail{Origem: "site", Detalhe: c.detalhe}); got != c.invalid {
			t.Errorf("%s: inválido = %v, quer %v", c.nome, got, c.invalid)
		}
	}
	if !detalheConsentimentoInvalido(AlterarConsentimentoEmail{Ativo: true, Origem: "importacao"}) {
		t.Error("importação autorizada sem detalhe segue inválida")
	}
}
