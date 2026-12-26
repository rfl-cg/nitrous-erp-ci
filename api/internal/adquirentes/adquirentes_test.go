package adquirentes

import (
	"bytes"
	"compress/gzip"
	"testing"
)

type falsa struct{}

func (falsa) ID() string                           { return "teste" }
func (falsa) Nome() string                         { return "Teste" }
func (falsa) Ler(string, []byte) (*Arquivo, error) { return &Arquivo{Adquirente: "teste"}, nil }

func TestRegistro(t *testing.T) {
	Registrar(falsa{})
	Registrar(falsa{}) // registrar de novo troca, não derruba (o app sobe várias vezes nos testes)
	a, ok := Obter("teste")
	if !ok || a.Nome() != "Teste" {
		t.Fatal("adaptador não registrado")
	}
	if _, ok := Obter("inexistente"); ok {
		t.Fatal("não deveria existir")
	}
	achou := false
	for _, id := range IDs() {
		achou = achou || id == "teste"
	}
	if !achou {
		t.Fatal("IDs")
	}
}

func TestDescompactar(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write([]byte("<x/>"))
	zw.Close()
	b, err := Descompactar(buf.Bytes())
	if err != nil || string(b) != "<x/>" {
		t.Fatalf("gzip: %q %v", b, err)
	}
	if b, err := Descompactar([]byte("texto")); err != nil || string(b) != "texto" {
		t.Fatalf("puro: %q %v", b, err)
	}
	if _, err := Descompactar([]byte{0x1f, 0x8b, 1, 2, 3}); err == nil {
		t.Fatal("gzip quebrado deveria falhar")
	}
	// bomba de descompressão: passa do limite
	var grande bytes.Buffer
	gz := gzip.NewWriter(&grande)
	gz.Write(make([]byte, MaxBytes+10))
	gz.Close()
	if _, err := Descompactar(grande.Bytes()); err == nil {
		t.Fatal("arquivo grande demais deveria falhar")
	}
}
