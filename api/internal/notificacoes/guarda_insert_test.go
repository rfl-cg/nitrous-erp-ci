package notificacoes

import (
	"path/filepath"
	"regexp"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

var insertAvulso = regexp.MustCompile(`(?i)INSERT\s+INTO\s+(public\.)?"?notificacoes\b`)

// insertsAvulsos devolve um achado por arquivo que escreve um INSERT em notificacoes à mão. gravar.go (o dono) fica liberado.
func insertsAvulsos(fontes []arqtest.Fonte) []string {
	var achados []string
	for _, f := range fontes {
		if filepath.Base(f.Rel) == "gravar.go" || !insertAvulso.Match(f.Texto) {
			continue
		}
		achados = append(achados, f.Rel+": INSERT INTO notificacoes à mão; use notificacoes.GravarAvisoTx (DUP-13)")
	}
	return achados
}

// TestNenhumInsertAvulsoEmNotificacoes (DUP-13): todo aviso do sino entra por GravarAvisoTx (ou pela fila do consumidor, que usa o mesmo
// SQL). Um INSERT escrito à mão fora de gravar.go reprova. Exceções: testes (preparam dados) e migrations (não são varridas aqui).
func TestNenhumInsertAvulsoEmNotificacoes(t *testing.T) {
	fontes := arqtest.Fontes(t, filepath.Join("..", "..", "internal"), arqtest.Opcoes{SemParse: true})
	if len(fontes) < 100 {
		t.Fatalf("esperava centenas de arquivos em internal/, achei %d (caminho errado?)", len(fontes))
	}
	for _, a := range insertsAvulsos(fontes) {
		t.Error(a)
	}
}

// Caso plantado: o INSERT à mão reprova; o mesmo INSERT em gravar.go (o dono) é liberado.
func TestGuardaInsertAcheiaOPlantado(t *testing.T) {
	const sql = "package x\n\nconst q = `INSERT INTO notificacoes (id) VALUES ($1)`\n"
	fontes := []arqtest.Fonte{
		arqtest.Plantada(t, "x/avulso.go", sql),
		arqtest.Plantada(t, "notificacoes/gravar.go", sql),
		arqtest.Plantada(t, "x/outro.go", "package x\n\nconst q = `SELECT 1`\n"),
	}
	achados := insertsAvulsos(fontes)
	if len(achados) != 1 || achados[0][:len("x/avulso.go:")] != "x/avulso.go:" {
		t.Fatalf("esperava só x/avulso.go, veio %v", achados)
	}
}
