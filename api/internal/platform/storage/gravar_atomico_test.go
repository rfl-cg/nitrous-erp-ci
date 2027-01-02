package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

// Falha de leitura não deixa o destino pela metade nem arquivo temporário, com ou sem escrita forçada.
func TestGravarAtomico(t *testing.T) {
	for _, sincronizar := range []bool{false, true} {
		pasta := t.TempDir()
		destino := filepath.Join(pasta, "a")
		if err := GravarAtomico(destino, strings.NewReader("antigo"), sincronizar); err != nil {
			t.Fatal(err)
		}
		if GravarAtomico(destino, iotest.ErrReader(errors.New("queda")), sincronizar) == nil {
			t.Fatal("sem erro")
		}
		b, err := os.ReadFile(destino)
		info, errInfo := os.Stat(destino)
		itens, errDir := os.ReadDir(pasta)
		if err != nil || errInfo != nil || errDir != nil || string(b) != "antigo" || info.Mode().Perm() != 0o600 || len(itens) != 1 {
			t.Fatalf("sincronizar=%v conteúdo=%q itens=%d", sincronizar, b, len(itens))
		}
	}
}
