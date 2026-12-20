package cnab

import "testing"

// TestCedenteComCNPJDeLetras (ROB-134): a loja tem CNPJ, só que o arquivo não o leva. A mensagem diz isso, e os números
// que sobram nunca passam por CPF.
func TestCedenteComCNPJDeLetras(t *testing.T) {
	const letras = "O CNPJ da loja tem letras, e o boleto ainda não aceita este formato."
	for doc, quer := range map[string]string{
		"52998224725":        "",
		"11.222.333/0001-81": "",
		"12AHD345000198":     letras,
		"12.ABC.345/01DE-35": letras,
		"":                   "A loja precisa de CNPJ (Configurações › Lojas).",
	} {
		c := cedenteBB()
		c.Documento = doc
		for _, b := range Catalogo() {
			for _, f := range b.Formatos {
				l, err := Obter(b.Codigo, f)
				if err != nil {
					t.Fatal(err)
				}
				if got := l.ValidarCedente(c)["loja"]; got != quer {
					t.Errorf("%s %s, documento %q: %q, quer %q", b.Codigo, f, doc, got, quer)
				}
			}
		}
	}
}
