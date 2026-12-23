package notas

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/numeracao/numeracaotest"
	"nitrous/api/internal/platform/apperr"
)

// DUP-138: numeroPara passou a usar numeracao.Escolher. Este teste guarda a cópia da função de antes e prova, sem banco, que as
// duas fazem as mesmas consultas (SQL, argumentos e ordem) e devolvem o mesmo número e o mesmo erro.

// numeroPara devolve o número informado (se estiver livre) ou o próximo da loja, e avança o contador.
func numeroParaAntigo(ctx context.Context, tx pgx.Tx, modelo int, loja uuid.UUID, serie, ambiente int, id uuid.UUID, informado *int64) (int64, error) {
	// Serializa tanto números manuais quanto automáticos na loja.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM fiscal_lojas WHERE loja_id=$1 FOR UPDATE`, loja); err != nil {
		return 0, err
	}
	livre := func(num int64) (bool, error) {
		var existe bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM notas_fiscais WHERE loja_id = $1 AND modelo = $2 AND serie = $3 AND numero = $4 AND deleted_at IS NULL AND id <> $5 AND ambiente=$6) OR EXISTS(SELECT 1 FROM fiscal_inutilizacoes WHERE loja_id=$1 AND modelo=$2 AND serie=$3 AND $4 BETWEEN numero_inicial AND numero_final AND ambiente=$6 AND status='homologada')`,
			loja, modelo, serie, num, id, ambiente).Scan(&existe)
		if err == nil && !existe {
			existe, err = numeroConsumido(ctx, tx, modelo, loja, serie, ambiente, num)
		}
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
		return *informado, elevarUltimo(ctx, tx, loja, modelo, serie, ambiente, *informado)
	}
	for range 1000 {
		num, err := avancarUltimo(ctx, tx, loja, modelo, serie, ambiente)
		if err != nil {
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
	cs := numeracaotest.Cenarios(boom, "audit_log")
	// NF-e: além das notas e inutilizações, a conferência de «número consumido» (audit_log) também entra.
	cs = append(cs,
		numeracaotest.Cenario{Nome: "informado consumido na SEFAZ", Informado: ptrN(9), Ultimo: 3, Ocupado: func(c numeracaotest.Chamada, n int64) bool {
			return strings.Contains(c.SQL, "audit_log") && n == 9
		}},
		numeracaotest.Cenario{Nome: "sem informado, o 1.º consumido e o 2.º livre", Ultimo: 0, Ocupado: func(c numeracaotest.Chamada, n int64) bool {
			return strings.Contains(c.SQL, "audit_log") && n == 1
		}},
		numeracaotest.Cenario{Nome: "erro na conferência de consumido", Informado: ptrN(5), Falha: func(c numeracaotest.Chamada) error {
			if strings.Contains(c.SQL, "audit_log") {
				return boom
			}
			return nil
		}},
	)
	for _, modelo := range []int{NFe, NFCe} {
		t.Run(fmt.Sprint("modelo ", modelo), func(t *testing.T) {
			numeracaotest.Comparar(t, cs,
				func(tx pgx.Tx, inf *int64) (int64, error) {
					return numeroPara(context.Background(), tx, modelo, loja, 2, 1, id, inf)
				},
				func(tx pgx.Tx, inf *int64) (int64, error) {
					return numeroParaAntigo(context.Background(), tx, modelo, loja, 2, 1, id, inf)
				})
		})
	}
}

func ptrN(n int64) *int64 { return &n }
