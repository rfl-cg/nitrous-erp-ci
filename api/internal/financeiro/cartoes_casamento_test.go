package financeiro

import "testing"

// O NSU escrito na conta só vale como palavra inteira: «12345» não é «0012345».
func TestTextoTemCodigo(t *testing.T) {
	casos := []struct {
		texto, codigo string
		quer          bool
	}{
		{"Venda balcão NSU-0002", "NSU-0002", true},
		{"venda nsu-0002 (cartão)", "NSU-0002", true},
		{"NSU-00021", "NSU-0002", false},
		{"x NSU-0002", "NSU-0002", true},
		{"pedido 1234567 pago", "1234567", true},
		{"pedido 91234567", "1234567", false},
		{"pedido 12345678", "1234567", false},
		{"qualquer coisa", "", false},
		{"curto 12", "12", false}, // código curto demais não identifica nada
		{`{"nsu": "A1B2C3"}`, "A1B2C3", true},
	}
	for _, c := range casos {
		if got := textoTem(c.texto, c.codigo); got != c.quer {
			t.Errorf("textoTem(%q, %q) = %v, quer %v", c.texto, c.codigo, got, c.quer)
		}
	}
}

func TestModalidadeCombina(t *testing.T) {
	if !modalidadeCombina("debito", "cartao_debito") || modalidadeCombina("debito", "cartao_credito") || !modalidadeCombina("credito", "cartao_credito") || modalidadeCombina("credito", "cartao_debito") || modalidadeCombina("pix", "cartao_credito") {
		t.Fatal("modalidade")
	}
}
