package br

import "testing"

// ROB-133: a leitura de documento em texto é uma só para a planilha, o extrato, o boleto e os canais de venda.
func TestDocDeTextoEValidDoc(t *testing.T) {
	casos := []struct {
		nome, entrada, doc string
		forma, valido      bool
	}{
		{"CPF", "529.982.247-25", "52998224725", true, true},
		{"CPF com dígito errado tem a forma", "529.982.247-24", "52998224724", true, false},
		{"CNPJ numérico com rótulo", "CNPJ: 11.222.333/0001-81", "11222333000181", true, true},
		{"rótulo duplo e espaço não separável", "CPF/CNPJ 529.982.247-25", "52998224725", true, true},
		{"CNPJ com letras minúsculas", "12.abc.345/01de-35", "12ABC34501DE35", true, true},
		{"CNPJ com letras e dígito errado", "12.ABC.345/01DE-36", "12ABC34501DE36", false, false},
		{"começo que parece rótulo", "CPF45678000100", "CPF45678000100", false, false},
		{"texto junto fica como veio", "529.982.247-25 (meu)", "529.982.247-25 (meu)", false, false},
		{"vazio", "", "", false, false},
	}
	for _, c := range casos {
		doc, forma := DocDeTexto(c.entrada)
		if doc != c.doc || forma != c.forma || ValidDoc(doc) != c.valido {
			t.Errorf("%s: DocDeTexto(%q) = %q, %v e ValidDoc = %v", c.nome, c.entrada, doc, forma, ValidDoc(doc))
		}
	}
}
