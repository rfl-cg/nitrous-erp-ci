package conector

import "testing"

// ROB-133: o CNPJ alfanumérico mantém as letras; o documento só numérico sai como saía (br.Digits).
func TestDocumentoDoComprador(t *testing.T) {
	casos := []struct{ nome, informado, quer string }{
		{"vazio", "", ""},
		{"CPF", "529.982.247-25", "52998224725"},
		{"CNPJ numérico", "11.222.333/0001-81", "11222333000181"},
		{"numérico com pontuação estranha", " 529_982_247_25; ", "52998224725"},
		{"com rótulo", "CPF: 529.982.247-25", "52998224725"},
		{"com rótulo sem dois-pontos", "cnpj 11.222.333/0001-81", "11222333000181"},
		{"CNPJ com letras", "12.ABC.345/01DE-35", "12ABC34501DE35"},
		{"CNPJ com letras minúsculas e rótulo", "CNPJ: 12.abc.345/01de-35", "12ABC34501DE35"},
		{"CNPJ com 3 letras não vira CPF", "12.XYZ.345/0001-55", "12XYZ345000155"},
		{"sem número", "isento", ""},
		{"rótulo duplo", "CPF/CNPJ: 11.222.333/0001-81", "11222333000181"},
		{"texto depois do CPF", "529.982.247-25 (meu)", "52998224725"},
		{"texto antes do CPF", "meu CPF: 529.982.247-25", "52998224725"},
		{"nº antes do CNPJ", "nº 11.222.333/0001-81", "11222333000181"},
		{"texto em volta de CPF sem dígito certo", "529.982.247-24 (meu)", "52998224724MEU"},
		{"letra grudada não some", "52998224725ok", "52998224725OK"},
		{"letras no meio não somem", "12 XYZ 345/0001-56", "12XYZ345000156"},
	}
	for _, c := range casos {
		got := DocumentoDoComprador(c.informado)
		if got != c.quer {
			t.Errorf("%s: DocumentoDoComprador(%q) = %q, queria %q", c.nome, c.informado, got, c.quer)
		}
		if again := DocumentoDoComprador(got); again != got {
			t.Errorf("%s: normalizar de novo mudou %q para %q", c.nome, got, again)
		}
	}
}
