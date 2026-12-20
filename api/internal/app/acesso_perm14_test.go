package app_test

import (
	"context"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/vendas"
	"testing"
)

func TestAcessoPERM14(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	_, email := h.empresa("Gerente Compartilhado")
	p := authctx.Principal{Tipo: "usuario", TenantID: tenantDe(t, h, email)}
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE email=$1`, email).Scan(&p.UserID); err != nil {
		t.Fatal(err)
	}
	ctx = authctx.With(ctx, p)
	a, b := vendas.NewService(h.db, nil, ""), vendas.NewService(h.db, nil, "")
	for i, s := range []*vendas.Service{a, b, a, b, a, b} {
		_, err := s.ConferirCodigoGerente(ctx, "0000")
		e, ok := apperr.As(err)
		if !ok || (e.Kind == apperr.KindTooManyRequests) != (i == 5) {
			t.Fatalf("tentativa %d: %v", i, err)
		}
	}
}
