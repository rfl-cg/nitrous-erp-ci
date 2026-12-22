package db

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestViolouEClasseDeDado(t *testing.T) {
	pg := func(c string) *pgconn.PgError { return &pgconn.PgError{Code: c} }
	casos := []struct {
		nome   string
		err    error
		codigo string
		violou bool
		classe bool
	}{
		{"cru", pg(PGChaveEstrangeira), PGChaveEstrangeira, true, true},
		{"embrulhado com %w", fmt.Errorf("apagar: %w", pg(PGLockIndisponivel)), PGLockIndisponivel, true, false},
		{"duplo embrulho", fmt.Errorf("a: %w", fmt.Errorf("b: %w", pg(PGCheck))), PGCheck, true, true},
		{"parametro invalido", pg(PGParametroInvalido), PGParametroInvalido, true, true},
		{"outro codigo", pg(PGCheck), PGChaveEstrangeira, false, true},
		{"classe 40", pg("40001"), PGCheck, false, false},
		{"texto não conta", errors.New("ERROR: violates foreign key (SQLSTATE 23503)"), PGChaveEstrangeira, false, false},
		{"nil", nil, PGChaveEstrangeira, false, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := Violou(c.err, c.codigo); got != c.violou {
				t.Errorf("Violou = %v, quer %v", got, c.violou)
			}
			if got := ClasseDeDado(c.err); got != c.classe {
				t.Errorf("ClasseDeDado = %v, quer %v", got, c.classe)
			}
		})
	}
	if !Violou(pg(PGCheck), PGChaveEstrangeira, PGCheck) {
		t.Error("Violou com vários códigos deveria aceitar qualquer um")
	}
	if Violou(pg(PGCheck)) {
		t.Error("Violou sem códigos não deveria casar")
	}
}
