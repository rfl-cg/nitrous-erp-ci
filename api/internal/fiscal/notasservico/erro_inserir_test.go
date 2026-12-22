package notasservico

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"nitrous/api/internal/platform/apperr"
)

// Os índices de nota ativa voltam crus (o retry de gerarDeVenda e de EmitirDeRecebimento precisa do PgError); o do número vira erro de campo.
func TestErroInserirNota(t *testing.T) {
	for _, c := range []string{"notas_servico_pedido_ativa_uq", "notas_servico_lancamento_ativa_uq"} {
		err := erroInserirNota(&pgconn.PgError{Code: "23505", ConstraintName: c})
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.ConstraintName != c {
			t.Fatalf("%s deveria voltar cru: %v", c, err)
		}
	}
	err := erroInserirNota(&pgconn.PgError{Code: "23505", ConstraintName: "notas_servico_numero_uq"})
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		t.Fatalf("o índice do número vira erro de campo: %v", err)
	}
	if _, ok := apperr.As(err); !ok {
		t.Fatalf("esperava apperr: %v", err)
	}
}
