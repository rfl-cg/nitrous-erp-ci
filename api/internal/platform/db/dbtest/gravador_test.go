package dbtest

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestGravadorSemResponderAnotaEDevolveErro(t *testing.T) {
	ctx, g := context.Background(), &Gravador{}
	if _, err := g.Exec(ctx, "UPDATE t SET a = $1", 1); !errors.Is(err, ErrGravado) {
		t.Fatalf("Exec: %v", err)
	}
	if rows, err := g.Query(ctx, "SELECT 1"); rows != nil || !errors.Is(err, ErrGravado) {
		t.Fatalf("Query: %v %v", rows, err)
	}
	var n int
	if err := g.QueryRow(ctx, "SELECT 2", "x", 2).Scan(&n); !errors.Is(err, ErrGravado) {
		t.Fatalf("QueryRow: %v", err)
	}
	want := []Chamada{{"Exec", "UPDATE t SET a = $1", []any{1}}, {"Query", "SELECT 1", nil}, {"QueryRow", "SELECT 2", []any{"x", 2}}}
	if !reflect.DeepEqual(g.Chamadas, want) {
		t.Fatalf("chamadas: %+v", g.Chamadas)
	}
	if v := g.Vistas(); !reflect.DeepEqual(v, []string{`"UPDATE t SET a = $1"|[1]`, `"SELECT 1"|[]`, `"SELECT 2"|[x 2]`}) {
		t.Fatalf("vistas: %q", v)
	}
	if g.Gravacoes() != 1 {
		t.Fatalf("gravações: %d", g.Gravacoes())
	}
}

func TestGravadorResponde(t *testing.T) {
	ctx, id := context.Background(), uuid.New()
	boom := errors.New("boom")
	g := &Gravador{}
	g.Responder = func(c Chamada) Resposta {
		switch c.Tipo {
		case "Exec":
			return Resposta{Erro: boom}
		case "Query":
			return Resposta{Linhas: [][]any{{id, 1}, {uuid.Nil, 2}}}
		}
		if c.SQL == "vazio" {
			return Resposta{SemLinha: true}
		}
		return Resposta{Valores: []any{"nome", true}}
	}
	if _, err := g.Exec(ctx, "x"); !errors.Is(err, boom) {
		t.Fatalf("Exec: %v", err)
	}
	rows, err := g.Query(ctx, "y")
	if err != nil {
		t.Fatal(err)
	}
	var vistos []int
	for rows.Next() {
		var u uuid.UUID
		var n int
		if err := rows.Scan(&u, &n); err != nil {
			t.Fatal(err)
		}
		vistos = append(vistos, n)
	}
	if !reflect.DeepEqual(vistos, []int{1, 2}) || rows.Err() != nil {
		t.Fatalf("linhas: %v %v", vistos, rows.Err())
	}
	var nome string
	var ok bool
	if err := g.QueryRow(ctx, "z").Scan(&nome, &ok); err != nil || nome != "nome" || !ok {
		t.Fatalf("QueryRow: %v %q %v", err, nome, ok)
	}
	if err := g.QueryRow(ctx, "z").Scan(&nome); err == nil {
		t.Fatal("destinos e valores em número diferente deveriam falhar")
	}
	if err := g.QueryRow(ctx, "vazio").Scan(&nome); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("sem linha: %v", err)
	}
	if len(g.Chamadas) != 5 {
		t.Fatalf("toda consulta é anotada antes de responder: %d", len(g.Chamadas))
	}
}
