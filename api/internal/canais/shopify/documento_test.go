package shopify

import (
	"encoding/json"
	"testing"
)

// ROB-133: o atributo de documento aceita o CNPJ alfanumérico; texto que não é documento não toma o lugar do atributo seguinte.
func TestDocumentoDoAtributoShopify(t *testing.T) {
	casos := []struct{ nome, atributos, quer string }{
		{"CNPJ com letras", `[{"key":"cnpj","value":"12.ABC.345/01DE-35"}]`, "12ABC34501DE35"},
		{"CNPJ com 3 letras", `[{"key":"cpf_cnpj","value":"12.XYZ.345/0001-55"}]`, "12XYZ345000155"},
		{"CNPJ numérico", `[{"key":"CPF/CNPJ","value":"11.222.333/0001-81"}]`, "11222333000181"},
		{"CPF com rótulo", `[{"key":"documento","value":"CPF: 529.982.247-25"}]`, "52998224725"},
		{"texto antes do CPF", `[{"key":"cnpj","value":"sem cnpj 123"},{"key":"cpf","value":"529.982.247-25"}]`, "52998224725"},
		{"CNPJ com letras inválido não vira CPF", `[{"key":"cnpj","value":"12.XYZ.345/0001-56"}]`, ""},
	}
	for _, c := range casos {
		var p pedidoShop
		if err := json.Unmarshal([]byte(`{"customAttributes":`+c.atributos+`}`), &p); err != nil {
			t.Fatal(err)
		}
		if len(p.Atributos) == 0 {
			t.Fatalf("%s: atributos não lidos", c.nome)
		}
		if got := p.documento(); got != c.quer {
			t.Errorf("%s: %q, queria %q", c.nome, got, c.quer)
		}
	}
}
