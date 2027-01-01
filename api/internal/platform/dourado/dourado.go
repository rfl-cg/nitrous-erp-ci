// Package dourado dá aos testes sem banco o que a regra 11 pede de uma troca de montagem de SQL (DUP-199, DUP-200): o texto da consulta e
// a lista de argumentos que cada caso manda ao banco continuam byte a byte os de antes. O arquivo «dourado» é gerado no commit anterior à
// troca (NITROUS_GERAR_DOURADO=1) e o teste compara a montagem de agora com ele. Só os testes importam este pacote.
package dourado

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db/dbtest"
)

// Gravador é o dbtest.Gravador no modo do dourado: cada consulta (texto e argumentos) é anotada e devolve erro em seguida (ErrGravado), e
// o código sob teste, que monta o SQL e para no primeiro erro, não precisa de banco. Vistas() e Linha dão o que o arquivo guarda.
type Gravador struct {
	dbtest.Gravador
	// ExisteSempre faz a consulta dos conferidores de id (relatorios.confere) responder «existe» sem anotar: o caso segue até a
	// consulta que interessa.
	ExisteSempre bool
	// SemLinhas faz o Query anotar a consulta e responder «nenhuma linha» em vez de erro (QueryRow continua devolvendo erro): o caso segue
	// até a consulta seguinte, a que usa o resultado.
	SemLinhas bool
}

// ErrGravado é o erro que o Gravador devolve depois de anotar a consulta.
var ErrGravado = dbtest.ErrGravado

func (g *Gravador) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if g.SemLinhas {
		g.Anota("Query", sql, args)
		return &dbtest.Linhas{}, nil
	}
	return g.Gravador.Query(ctx, sql, args...)
}

func (g *Gravador) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if g.ExisteSempre && strings.HasPrefix(sql, "SELECT EXISTS(") {
		return dbtest.Linha{Valores: []any{true}}
	}
	// DUP-140: o relatório valida um ID por vez pelo catálogo de db.
	// x:ok confere: identifica a consulta do catálogo no gravador, sem executar SQL.
	if g.ExisteSempre && len(args) == 1 && strings.HasPrefix(sql, "SELECT count(DISTINCT id) FROM ") && strings.Contains(sql, " WHERE id = ANY($1)") {
		if ids, ok := args[0].([]uuid.UUID); ok && len(ids) == 1 {
			return dbtest.Linha{Valores: []any{1}}
		}
	}
	return g.Gravador.QueryRow(ctx, sql, args...)
}

// Linha é «nome|consultas» do caso, no formato do arquivo dourado; extras entram depois das consultas (ex.: um pânico que o teste pegou).
func (g *Gravador) Linha(nome string, extras ...string) string {
	return nome + "|" + strings.Join(append(g.Vistas(), extras...), ";")
}

// Confere compara as linhas obtidas com as do arquivo (um caso por linha). Com NITROUS_GERAR_DOURADO preenchido, grava o arquivo em vez
// de comparar: rode assim no commit anterior à troca, nunca depois.
func Confere(t *testing.T, arquivo string, obtido []string) {
	t.Helper()
	if os.Getenv("NITROUS_GERAR_DOURADO") != "" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(arquivo, []byte(strings.Join(obtido, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	bruto, err := os.ReadFile(arquivo)
	if err != nil {
		t.Fatal(err)
	}
	esperado := strings.Split(strings.TrimRight(string(bruto), "\n"), "\n")
	if len(obtido) != len(esperado) {
		t.Fatalf("casos: %d, dourado: %d", len(obtido), len(esperado))
	}
	for i := range esperado {
		if obtido[i] != esperado[i] {
			t.Errorf("o SQL mudou\n  antes: %s\n  agora: %s", esperado[i], obtido[i])
		}
	}
}
