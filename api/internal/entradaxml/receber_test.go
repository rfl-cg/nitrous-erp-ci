package entradaxml

import (
	"archive/zip"
	"bytes"
	"fmt"
	"testing"
)

// O que é conferido é o que é importado: um anexo ignorado fora do .zip não pode empurrar uma NF-e sem protocolo para depois do teto
// de recusados da conferência (ela entraria direto sem ter sido olhada).
func TestConferenciaDeProtocoloOlhaOsMesmosArquivosDaImportacao(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for i := 0; i < 199; i++ {
		if _, err := w.Create(fmt.Sprintf("lixo%03d.txt", i)); err != nil {
			t.Fatal(err)
		}
	}
	f, err := w.Create("nota.xml")
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("<NFe></NFe>"))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	anexos := []Anexo{{Nome: "danfe.pdf", Conteudo: []byte("%PDF")}, {Nome: "notas.zip", Conteudo: buf.Bytes()}}
	xmls, _, ignorados := expandir(anexosDe(anexos))
	if len(xmls) != 1 || len(ignorados) != 1 {
		t.Fatalf("xmls %d, ignorados %v", len(xmls), ignorados)
	}
	if todasProtocoladas(anexos) {
		t.Fatal("a NF-e sem protocolo deveria segurar a mensagem")
	}
}
