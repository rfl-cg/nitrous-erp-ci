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
	p := authctx.Principal{Tipo: "usuario", TenantID: tenantDe(t, h, email), AcessoModos: map[string]string{"vendas": "ativo"}}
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

// Com as aprovações desligadas o código de gerente segue como antes: limite em memória por instância e qualquer principal com usuário.
func TestAcessoPERM14Desligado(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	_, email := h.empresa("Gerente Desligado")
	p := authctx.Principal{Tipo: "chave", TenantID: tenantDe(t, h, email)}
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE email=$1`, email).Scan(&p.UserID); err != nil {
		t.Fatal(err)
	}
	ctx = authctx.With(ctx, p)
	a, b := vendas.NewService(h.db, nil, ""), vendas.NewService(h.db, nil, "")
	for i, s := range []*vendas.Service{a, b, a, b, a, b} {
		if _, err := s.ConferirCodigoGerente(ctx, "0000"); err != nil {
			if e, ok := apperr.As(err); ok && (e.Kind == apperr.KindForbidden || e.Kind == apperr.KindTooManyRequests) {
				t.Fatalf("tentativa %d bloqueada com o recurso desligado: %v", i, err)
			}
		}
	}
	for i := 0; i < 6; i++ {
		_, err := a.ConferirCodigoGerente(ctx, "0000")
		e, ok := apperr.As(err)
		if (ok && e.Kind == apperr.KindTooManyRequests) != (i >= 2) {
			t.Fatalf("limite em memória da instância, tentativa %d: %v", i, err)
		}
	}
}
