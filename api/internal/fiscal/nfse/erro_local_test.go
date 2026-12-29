package nfse

import (
	"errors"
	"testing"

	"nitrous/api/internal/fiscal"
)

// O que falha antes de abrir a conexão é marcado: a nota não pode ficar esperando uma resposta que nunca virá.
func TestEmitirMarcaFalhaAntesDoEnvio(t *testing.T) {
	c, _ := certificadoTeste(t)
	cli, err := Novo(Config{Ambiente: fiscal.Homologacao, Certificado: c, ExecutavelXMLLint: "/executavel/inexistente"})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	_, err = cli.Emitir(t.Context(), dpsTeste())
	var antes ErroAntesDoEnvio
	if !errors.As(err, &antes) {
		t.Fatalf("falha local sem marca: %v", err)
	}
}
