package financeiro

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

var errChegouAoBanco = errors.New("chegou ao banco")

// txSentinela falha na primeira consulta: se travarLinha passar da permissão, o erro é este (e não um 403). Qualquer outro
// método (Exec, QueryRow…) derruba o teste com pânico, porque a interface embutida é nula.
type txSentinela struct{ pgx.Tx }

func (txSentinela) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errChegouAoBanco
}

// SEG-48: travarLinha (o funil de toda ação sobre a linha do extrato) exige financeiro.baixar ANTES do SELECT … FOR UPDATE.
// Sem a permissão, o 403 sai sem tocar no banco: a pessoa não trava a linha nem recebe 404/409 no lugar do 403.
func TestTravarLinhaExigeBaixarAntesDeTravar(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{"financeiro.receber.ver", "financeiro.pagar.ver", "financeiro.extrato.ver"}})
	// tx nulo: tocar nele seria pânico; o 403 tem de sair antes.
	_, err := travarLinha(ctx, nil, uuid.New(), uuid.New())
	if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindForbidden {
		t.Fatalf("sem financeiro.baixar esperava 403, veio %v", err)
	}

	ctx = authctx.With(context.Background(), authctx.Principal{Perms: []string{permBaixar}})
	if _, err := travarLinha(ctx, txSentinela{}, uuid.New(), uuid.New()); !errors.Is(err, errChegouAoBanco) {
		t.Fatalf("com financeiro.baixar esperava passar da checagem e chegar ao banco, veio %v", err)
	}
}

// SEG-48: ConciliarComTarifa consulta a linha antes do funil; a permissão vem antes dessa consulta (Service sem banco: o s.db nulo derrubaria o teste).
func TestConciliarComTarifaExigeBaixarAntesDeConsultar(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{"financeiro.receber.ver"}})
	var s Service
	_, err := s.ConciliarComTarifa(ctx, ConciliarTarifaIn{LinhaID: uuid.New(), LancamentoID: uuid.New()})
	if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindForbidden {
		t.Fatalf("sem financeiro.baixar esperava 403, veio %v", err)
	}
}
