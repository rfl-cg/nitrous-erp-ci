package canais

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/canais/conector"
)

// chaveEtiquetaAntiga é a implementação de antes do DUP-125 (SHA-256 em streaming, escrito à mão), copiada para provar que a
// chave gravada no arquivo de etiquetas não muda um caractere.
func chaveEtiquetaAntiga(conta uuid.UUID, formato string, reimp bool, ids []uuid.UUID) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%t", conta, formato, reimp)
	for _, id := range ids {
		h.Write([]byte("|" + id.String()))
	}
	return hex.EncodeToString(h.Sum(nil)) // token:ok cópia da implementação antiga, para comparar
}

func TestChaveEtiquetaIgualAAntiga(t *testing.T) {
	conta := uuid.MustParse("0192f1c2-7a55-7b1e-9c3d-5f0e2a4b6c80")
	var ids []uuid.UUID
	for i := 0; i < 12; i++ {
		ids = append(ids, uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(i)}))
	}
	formatos := []string{conector.EtiquetaPDF, conector.EtiquetaZPL, ""}
	quantos := []int{0, 1, 2, 12}
	casos := 0
	for _, f := range formatos {
		for _, reimp := range []bool{false, true} {
			for _, n := range quantos {
				for _, c := range []uuid.UUID{conta, uuid.Nil} {
					got := chaveEtiqueta(c, f, reimp, ids[:n])
					if want := chaveEtiquetaAntiga(c, f, reimp, ids[:n]); got != want {
						t.Errorf("formato=%q reimp=%t n=%d conta=%s: %s, antes era %s", f, reimp, n, c, got, want)
					}
					casos++
				}
			}
		}
	}
	if casos < 30 {
		t.Fatalf("só %d combinações", casos)
	}
	// A ordem dos ids faz parte da chave gravada.
	if a, b := chaveEtiqueta(conta, "pdf", false, ids[:2]), chaveEtiqueta(conta, "pdf", false, []uuid.UUID{ids[1], ids[0]}); a == b {
		t.Fatal("a ordem dos ids tem de mudar a chave")
	}
}
