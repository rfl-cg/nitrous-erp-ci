package nfse

import (
	"bytes"
	"os"
	"testing"
)

func FuzzReceberNFSe(f *testing.F) {
	xml, err := os.ReadFile("../danfse/testdata/nfse_autorizada.xml")
	if err != nil {
		f.Fatal(err)
	}
	const chave = "35503082211444777000161000000000000126110123456789"
	z, err := compactar(xml)
	if err != nil {
		f.Fatal(err)
	}
	if _, err := preencherNota(resposta{Chave: chave, XML: z}, chave, ""); err != nil {
		f.Fatal(err)
	}
	f.Add(chave, xml)
	f.Add(chave, []byte(`<NFSe/>`))
	f.Fuzz(func(t *testing.T, chave string, xml []byte) {
		if len(chave) > 128 || len(xml) > 64<<10 {
			return
		}
		z, err := compactar(xml)
		if err != nil {
			t.Fatal(err)
		}
		nota, err := preencherNota(resposta{Chave: chave, XML: z}, chave, "")
		if err == nil && (nota.Chave != chave || !bytes.Equal(nota.XML, xml)) {
			t.Fatal("resposta da NFS-e alterou a chave ou o XML recebido")
		}
	})
}
