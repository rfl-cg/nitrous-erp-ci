package notasservico

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/numeracao/numeracaotest"
	"nitrous/api/internal/platform/apperr"
)

// DUP-138: numeroPara passou a usar numeracao.Escolher. Este teste guarda a cópia da função de antes e prova, sem banco, que as
// duas fazem as mesmas consultas (SQL, argumentos e ordem) e devolvem o mesmo número e o mesmo erro.

// numeroPara devolve o número informado (se estiver livre) ou o próximo da loja, e avança o contador.
func numeroParaAntigo(ctx context.Context, tx pgx.Tx, loja uuid.UUID, serie, ambiente int, id uuid.UUID, informado *int64) (int64, error) {
	if err := garantirLoja(ctx, tx, loja); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM nfse_lojas WHERE loja_id = $1 FOR UPDATE`, loja); err != nil {
		return 0, err
	}
	livre := func(num int64) (bool, error) {
		var existe bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM notas_servico WHERE loja_id = $1 AND ambiente = $2 AND serie = $3 AND numero = $4 AND id <> $5)`, loja, ambiente, serie, num, id).Scan(&existe)
		return !existe, err
	}
	if informado != nil && *informado > 0 {
		ok, err := livre(*informado)
		if err != nil {
			return 0, err
		}
		if !ok {
			return 0, apperr.Invalid(map[string]string{"numero": fmt.Sprintf("Já existe a nota nº %d na série %d desta loja.", *informado, serie)})
		}
		_, err = tx.Exec(ctx, `UPDATE nfse_lojas SET ultimo = greatest(ultimo, $2) WHERE loja_id = $1`, loja, *informado)
		return *informado, err
	}
	for range 1000 {
		var num int64
		if err := tx.QueryRow(ctx, `UPDATE nfse_lojas SET ultimo = ultimo + 1 WHERE loja_id = $1 RETURNING ultimo`, loja).Scan(&num); err != nil {
			return 0, err
		}
		ok, err := livre(num)
		if err != nil {
			return 0, err
		}
		if ok {
			return num, nil
		}
	}
	return 0, apperr.InvalidMsg("Não foi possível encontrar um número livre para a nota.")
}

func TestNumeroPara_IgualAoDeAntes(t *testing.T) {
	boom := errors.New("boom")
	loja, id := uuid.New(), uuid.New()
	numeracaotest.Comparar(t, numeracaotest.Cenarios(boom, ""),
		func(tx pgx.Tx, inf *int64) (int64, error) {
			return numeroPara(context.Background(), tx, loja, 2, 1, id, inf)
		},
		func(tx pgx.Tx, inf *int64) (int64, error) {
			return numeroParaAntigo(context.Background(), tx, loja, 2, 1, id, inf)
		})
}
