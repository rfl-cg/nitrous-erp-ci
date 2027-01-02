package arquivo

import "testing"

func TestAviso(t *testing.T) {
	for _, c := range []struct {
		nome, conteudo, quer string
	}{
		{"nota.pdf", "%PDF-1.4", ""},
		{"foto.jpg", "\xff\xd8\xff", ""},
		{"setup.exe", "x", AvisoExecutavel},
		{"relatorio.pdf", "MZ\x90\x00", AvisoExecutavel},
		{"planilha.xlsm", "x", AvisoMacro},
		{"antigo.doc", "\xd0\xcf\x11\xe0", AvisoMacro},
		{"pagina.html", "<html>", AvisoPagina},
		{"desenho.svg", "<svg/>", AvisoPagina},
		{"disfarce.txt", "<script>alert(1)</script>", AvisoPagina},
		{"pacote.zip", "PK\x03\x04lixo", AvisoCompactado},
		{"pacote.rar", "Rar!\x1a", AvisoCompactado},
	} {
		if got := Aviso(c.nome, []byte(c.conteudo)); got != c.quer {
			t.Errorf("%s: %q, esperado %q", c.nome, got, c.quer)
		}
	}
}
