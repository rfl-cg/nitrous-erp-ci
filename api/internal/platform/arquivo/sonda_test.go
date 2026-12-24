package arquivo

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestSondaRevisao(t *testing.T) {
	zipar := func(nomes ...[2]string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for _, n := range nomes {
			w, _ := z.Create(n[0])
			_, _ = w.Write([]byte(n[1]))
		}
		_ = z.Close()
		return b.Bytes()
	}
	odt := [2]string{"mimetype", "application/vnd.oasis.opendocument.text"}
	casos := map[string][]byte{
		"odt com macro Basic":       zipar(odt, [2]string{"Basic/Standard/Module1.xml", "x"}),
		"odt com Scripts/python":    zipar(odt, [2]string{"Scripts/python/a.py", "import os"}),
		"zip qualquer com mimetype": zipar(odt, [2]string{"virus.exe", "MZ"}),
		"video mp4":                 []byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp42 video"),
		"video mov":                 []byte("\x00\x00\x00\x14ftypqt  \x00\x00\x02\x00qt   video"),
		"video webm":                append([]byte{0x1A, 0x45, 0xDF, 0xA3}, []byte("\x00\x00webm video\x00")...),
	}
	for nome, b := range casos {
		m, e, ok := Recebido(b, "x")
		t.Logf("SONDA %-28s aceito=%v mime=%s ext=%s", nome, ok, m, e)
	}
}
