package notasservico

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal/notas"
)

func zipDe(t *testing.T, entradas map[string][]byte, ordem []string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, n := range ordem {
		f, err := w.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(entradas[n])
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Muitos .zip pequenos e muito compressíveis: o orçamento descompactado e o limite de XMLs valem para a chamada inteira.
func TestExpandirArquivosLimiteGlobal(t *testing.T) {
	// 6 zips de ~30 MiB descompactados cada (30 entradas de 1 MiB de espaços): o total passaria de 100 MiB.
	grande := []byte(strings.Repeat(" ", notas.MaxTamanhoXML))
	entradas, ordem := map[string][]byte{}, []string{}
	for i := 0; i < 30; i++ {
		n := fmt.Sprintf("n%02d.xml", i)
		entradas[n], ordem = grande, append(ordem, n)
	}
	z := zipDe(t, entradas, ordem)
	var arqs []notas.ArquivoXML
	for i := 0; i < 20; i++ {
		arqs = append(arqs, notas.ArquivoXML{Nome: fmt.Sprintf("l%d.zip", i), Conteudo: z})
	}
	xmls, falhas := ExpandirArquivos(arqs)
	var bytesLidos int64
	for _, x := range xmls {
		bytesLidos += int64(len(x.Conteudo))
	}
	if bytesLidos > maxDescompactadoZip {
		t.Fatalf("leu %d bytes, o limite global é %d", bytesLidos, maxDescompactadoZip)
	}
	if len(xmls) > MaxXMLsNFSe || len(falhas) == 0 {
		t.Fatalf("xmls=%d falhas=%d", len(xmls), len(falhas))
	}
}

func TestExpandirArquivosLimiteDeXMLsEntreZips(t *testing.T) {
	entradas, ordem := map[string][]byte{}, []string{}
	for i := 0; i < 40; i++ {
		n := fmt.Sprintf("n%02d.xml", i)
		entradas[n], ordem = []byte("<a/>"), append(ordem, n)
	}
	z := zipDe(t, entradas, ordem)
	var arqs []notas.ArquivoXML
	for i := 0; i < 10; i++ {
		arqs = append(arqs, notas.ArquivoXML{Nome: fmt.Sprintf("l%d.zip", i), Conteudo: z})
	}
	xmls, falhas := ExpandirArquivos(arqs)
	if len(xmls) != MaxXMLsNFSe {
		t.Fatalf("esperava %d XMLs, veio %d", MaxXMLsNFSe, len(xmls))
	}
	if len(falhas) != 1 || !strings.Contains(falhas[0].Mensagem, "limite") {
		t.Fatalf("esperava um único aviso de limite: %+v", falhas)
	}
}

// Um .zip só com entradas recusadas não pode gerar mais que maxRecusados linhas.
func TestAbrirZipLimitaFalhas(t *testing.T) {
	entradas, ordem := map[string][]byte{}, []string{}
	for i := 0; i < maxEntradasZip; i++ {
		n := fmt.Sprintf("x%04d.txt", i)
		entradas[n], ordem = []byte("x"), append(ordem, n)
	}
	z := zipDe(t, entradas, ordem)
	_, falhas := ExpandirArquivos([]notas.ArquivoXML{{Nome: "a.zip", Conteudo: z}, {Nome: "b.zip", Conteudo: z}, {Nome: "c.zip", Conteudo: z}})
	if len(falhas) > maxRecusados+1 {
		t.Fatalf("%d falhas, o teto é %d", len(falhas), maxRecusados+1)
	}
}
