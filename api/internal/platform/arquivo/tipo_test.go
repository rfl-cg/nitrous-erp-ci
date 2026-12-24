package arquivo

import (
	"archive/zip"
	"bytes"
	"testing"
)

func zipCom(nomes ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range nomes {
		w, _ := z.Create(n)
		_, _ = w.Write([]byte("x"))
	}
	_ = z.Close()
	return b.Bytes()
}

func TestRecebido(t *testing.T) {
	aceitos := []struct {
		dados []byte
		nome  string
		ext   string
	}{
		{[]byte("\xff\xd8\xff\xe0xx"), "a.exe", ".jpg"},
		{[]byte("\x89PNG\r\n\x1a\nxx"), "", ".png"},
		{[]byte("%PDF-1.7 x"), "x.html", ".pdf"},
		{[]byte("OggS\x00\x02"), "", ".ogg"},
		{[]byte("\xff\xf1\x50\x80"), "", ".aac"},
		{[]byte("#!AMR\n"), "", ".amr"},
		{[]byte("a;b;c\n1;2;3\n"), "lista.CSV", ".csv"},
		{[]byte("<?xml version=\"1.0\"?><nfeProc/>"), "nota.xml", ".xml"},
		{[]byte("rem apaga tudo\n"), "a.bat", ".txt"},
		{zipCom("[Content_Types].xml", "xl/workbook.xml"), "p.zip", ".xlsx"},
		{zipCom("[Content_Types].xml", "word/document.xml"), "", ".docx"},
	}
	for _, c := range aceitos {
		if _, ext, ok := Recebido(c.dados, c.nome); !ok || ext != c.ext {
			t.Errorf("%q %q: ok=%v ext=%q, quero %q", c.dados[:4], c.nome, ok, ext, c.ext)
		}
	}
	recusados := [][]byte{
		nil,
		[]byte("<!DOCTYPE html><p>oi"),
		[]byte("   <svg xmlns=\"x\" onload=\"alert(1)\"/>"),
		[]byte("<?xml version=\"1.0\"?><svg/>"),
		[]byte("texto <script>alert(1)</script>"),
		[]byte("MZ\x90\x00\x03\x00\x00\x00"),
		[]byte("\x7fELF\x02\x01\x01\x00\x00\x00"),
		[]byte("\x00\x00\x00\x18ftypheic\x00\x00"),
		zipCom("qualquer.exe"),
		zipCom("[Content_Types].xml", "word/document.xml", "word/vbaProject.bin"),
		[]byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1\x00\x00"),
	}
	for _, d := range recusados {
		if mime, _, ok := Recebido(d, "x.txt"); ok {
			t.Errorf("%q: aceito como %s", d, mime)
		}
	}
}
