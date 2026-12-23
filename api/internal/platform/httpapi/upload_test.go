package httpapi

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/apperr"
)

// arquivoTeste imita o multipart.File e conta o Close.
type arquivoTeste struct {
	*bytes.Reader
	fechado int
	falha   error
}

func (a *arquivoTeste) Read(p []byte) (int, error) {
	if a.falha != nil {
		return 0, a.falha
	}
	return a.Reader.Read(p)
}
func (a *arquivoTeste) Close() error { a.fechado++; return nil }

func novoArquivo(n int) (*arquivoTeste, huma.FormFile) {
	a := &arquivoTeste{Reader: bytes.NewReader(bytes.Repeat([]byte("x"), n))}
	return a, huma.FormFile{File: a, IsSet: true, Size: int64(n), Filename: "a.txt"}
}

func TestLerUploadTamanhos(t *testing.T) {
	const max = 10
	for _, c := range []struct {
		nome       string
		tam, lidos int
	}{
		{"vazio", 0, 0},
		{"menor", max - 1, max - 1},
		{"igual ao teto", max, max},
		{"teto mais um", max + 1, max + 1},
		{"bem maior: devolve só max+1", 5 * max, max + 1},
	} {
		a, f := novoArquivo(c.tam)
		b, err := LerUpload(f, max)
		if err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		if len(b) != c.lidos {
			t.Fatalf("%s: leu %d bytes, queria %d", c.nome, len(b), c.lidos)
		}
		if a.fechado != 1 {
			t.Fatalf("%s: Close chamado %d vezes", c.nome, a.fechado)
		}
	}
}

func TestLerUploadSemArquivo(t *testing.T) {
	for _, f := range []huma.FormFile{{}, {IsSet: true}} {
		_, err := LerUpload(f, 10)
		var e *apperr.Error
		if !errors.As(err, &e) || e.Kind != apperr.KindInvalid || e.Msg != "Selecione o arquivo." {
			t.Fatalf("sem arquivo: %v", err)
		}
	}
}

func TestLerUploadFalhaDeLeitura(t *testing.T) {
	a, f := novoArquivo(5)
	a.falha = io.ErrUnexpectedEOF
	_, err := LerUpload(f, 10)
	var e *apperr.Error
	if !errors.As(err, &e) || e.Kind != apperr.KindInvalid || e.Msg != "Não foi possível ler o arquivo." {
		t.Fatalf("falha de leitura: %v", err)
	}
	// ROB-40: a causa fica no erro (para o log e o Sentry), e o texto ao usuário é o de sempre
	if !errors.Is(err, io.ErrUnexpectedEOF) || err.Error() != "Não foi possível ler o arquivo." {
		t.Fatalf("falha de leitura perdeu a causa ou mudou o texto: %v", err)
	}
	if a.fechado != 1 {
		t.Fatalf("Close chamado %d vezes", a.fechado)
	}
}
