package arquivo

import (
	"archive/zip"
	"strconv"
	"strings"
	"testing"
)

// Um ZIP que repete o índice de tipos faria inflar o mesmo bloco milhares de vezes; o total inflado é no máximo uma entrada de cada.
func TestEscritorioNaoInflaEntradaRepetida(t *testing.T) {
	var inflado int
	antes := lerDoZip
	lerDoZip = func(f *zip.File, max int64) ([]byte, bool) {
		b, ok := antes(f, max)
		inflado += len(b)
		return b, ok
	}
	t.Cleanup(func() { lerDoZip = antes })

	tipos := "<Types>" + strings.Repeat(" ", 1<<20-20) + "</Types>"
	pares := []string{"word/document.xml", "<a/>"}
	for range 200 {
		pares = append(pares, "[Content_Types].xml", tipos)
	}
	odt200 := []string{"content.xml", "<a/>"}
	for range 200 {
		odt200 = append(odt200, "mimetype", odt)
	}
	muitas := []string{"[Content_Types].xml", "<Types/>", "word/document.xml", "<a/>"}
	for i := range maxEntradasZip {
		muitas = append(muitas, "word/media/"+strconv.Itoa(i), "")
	}
	for nome, c := range map[string]struct {
		zip  []byte
		teto int
	}{
		"dois índices de tipos":   {zipDe("word/document.xml", "<a/>", "[Content_Types].xml", "<Types/>", "[Content_Types].xml", "<Types/>"), 1 << 20},
		"duzentos índices":        {zipDe(pares...), 1 << 20},
		"duzentos mimetype":       {zipDe(odt200...), 100},
		"entradas além do limite": {zipDe(muitas...), 0},
	} {
		inflado = 0
		if mime, _, ok := Recebido(c.zip, "a.docx"); ok {
			t.Errorf("%s: aceito como %s", nome, mime)
		}
		if inflado > c.teto {
			t.Errorf("%s: inflou %d bytes, teto %d", nome, inflado, c.teto)
		}
	}
	if _, ext, ok := Recebido(zipDe("[Content_Types].xml", "<Types/>", "word/document.xml", "<a/>"), "a.docx"); !ok || ext != ".docx" {
		t.Fatalf("documento válido recusado: %q", ext)
	}
}
