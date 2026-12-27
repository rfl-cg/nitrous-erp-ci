package edicao

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

func TestValidarOrdem(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	fora := uuid.New()
	agora := time.Now()
	pre := func(ids ...uuid.UUID) PrecondicaoColecao {
		p := PrecondicaoColecao{Ordens: map[string]int{}, Versoes: map[string]time.Time{}}
		for i, id := range ids {
			p.Ordens[id.String()] = i
			p.Versoes[id.String()] = agora
		}
		return p
	}
	semOrdens := pre(a, b)
	semOrdens.Ordens = map[string]int{}
	casos := []struct {
		nome  string
		ids   []uuid.UUID
		pre   PrecondicaoColecao
		campo string // vazio: passa
	}{
		{"sem precondicao passa", []uuid.UUID{a, a, fora}, PrecondicaoColecao{}, ""},
		{"permutacao valida", []uuid.UUID{b, a, c}, pre(a, b, c), ""},
		{"colecao vazia com precondicao vazia mas nao nula", nil, pre(), ""},
		{"id repetido", []uuid.UUID{a, a}, pre(a, b), "ids"},
		{"id fora da colecao", []uuid.UUID{a, fora}, pre(a, b), "ids"},
		{"faltando um id", []uuid.UUID{a}, pre(a, b), "ids"},
		{"id a mais", []uuid.UUID{a, b, c}, pre(a, b), "ids"},
		{"faltando a ordem", []uuid.UUID{a, b}, semOrdens, "ordens"},
		{"tamanho das ordens diferente", []uuid.UUID{a, b}, PrecondicaoColecao{
			Versoes: pre(a, b).Versoes,
			Ordens:  pre(a, b, c).Ordens,
		}, "ids"},
		{"so ordens sem versoes", []uuid.UUID{a}, PrecondicaoColecao{Ordens: map[string]int{a.String(): 0}}, "ids"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			err := ValidarOrdem(c.ids, c.pre)
			if c.campo == "" {
				if err != nil {
					t.Fatalf("esperava nil, veio %v", err)
				}
				return
			}
			e, ok := apperr.As(err)
			if !ok || e.Kind != apperr.KindInvalid {
				t.Fatalf("esperava erro inválido, veio %v", err)
			}
			if _, tem := e.Fields[c.campo]; !tem || len(e.Fields) != 1 {
				t.Fatalf("campo esperado %q, veio %v", c.campo, e.Fields)
			}
		})
	}
}
