package br

import "testing"

func TestValidCNPJ(t *testing.T) {
	validos := []string{
		"12.ABC.345/01DE-35", // exemplo oficial da Receita (alfanumérico)
		"12ABC34501DE35",
		"12.abc.345/01de-35", // minúsculas
		"11.222.333/0001-81", // numérico antigo
		"11222333000181",
		"00.000.000/0001-91",
	}
	for _, c := range validos {
		if !ValidCNPJ(c) {
			t.Errorf("%q deveria ser válido", c)
		}
	}
	invalidos := []string{
		"",
		"12.ABC.345/01DE-36",  // DV errado
		"12.ABC.345/01DE-3A",  // letra no DV
		"12.ABC.345/01DA-35",  // raiz alterada
		"12.ABC.345/01DE-3",   // curto
		"12.ABC.345/01DE-355", // longo
		"11.222.333/0001-82",
		"11111111111111",
		"AAAAAAAAAAAAAA",
	}
	for _, c := range invalidos {
		if ValidCNPJ(c) {
			t.Errorf("%q deveria ser inválido", c)
		}
	}
}

func TestDocCNPJEFormatDoc(t *testing.T) {
	if g := DocCNPJ(" 12.abc.345/01de-35 "); g != "12ABC34501DE35" {
		t.Fatalf("DocCNPJ: %q", g)
	}
	if g := DocCNPJ("11.222.333/0001-81"); g != "11222333000181" {
		t.Fatalf("DocCNPJ numérico: %q", g)
	}
	if g := FormatDoc("12ABC34501DE35"); g != "12.ABC.345/01DE-35" {
		t.Fatalf("FormatDoc alfanumérico: %q", g)
	}
	if g := FormatDoc("12abc34501de35"); g != "12.ABC.345/01DE-35" {
		t.Fatalf("FormatDoc minúsculo: %q", g)
	}
	if g := FormatDoc("11222333000181"); g != "11.222.333/0001-81" {
		t.Fatalf("FormatDoc numérico: %q", g)
	}
	if g := FormatDoc("12345678909"); g != "123.456.789-09" {
		t.Fatalf("FormatDoc CPF: %q", g)
	}
}

func TestCNPJRecusaCaracteresProibidos(t *testing.T) {
	for _, sufixo := range []string{"!", "\u00e9", "\x00"} {
		doc := "12ABC34501DE35" + sufixo
		if ValidCNPJ(doc) {
			t.Errorf("aceitou %q", doc)
		}
		if ValidCNPJ(DocCNPJ(doc)) {
			t.Errorf("normalizador ocultou caractere em %q", doc)
		}
	}
}

// DUP-72: a máscara de CPF única (antes copiada em pix.MascararChave e vendas.mascararCPF).
func TestMascararCPF(t *testing.T) {
	for in, want := range map[string]string{
		"52998224725":    "***.982.247-**",
		"529.982.247-25": "***.982.247-**",
		"5299822472":     "",
		"529982247251":   "",
		"":               "",
		"abc":            "",
	} {
		if got := MascararCPF(in); got != want {
			t.Errorf("MascararCPF(%q) = %q, esperado %q", in, got, want)
		}
	}
}
