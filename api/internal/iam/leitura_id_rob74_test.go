package iam

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/tokens"
)

// ROB-74: um claim que veio preenchido e não é id deixa de virar uuid.Nil em silêncio (a sessão seguia com o usuário zero):
// o Verify responde 401 «Token inválido.» e o desafio de 2 etapas, «A verificação expirou». Assinado com a chave certa, para
// provar que o que recusa é a leitura do id e não a assinatura. Sem banco: a recusa vem antes de qualquer consulta.
func TestVerifyRecusaIdIlegivelNoToken(t *testing.T) {
	s := NewService(nil, "segredo-de-teste-com-mais-de-32-caracteres")
	bom := uuid.NewString()
	casos := []struct {
		nome               string
		sub, tid, lid, fid string
		finalidade         string
	}{
		{"subject ilegível", "abc", bom, bom, bom, tokens.Acesso},
		{"tenant ilegível", bom, "1234", bom, bom, tokens.Acesso},
		{"loja ilegível", bom, bom, "loja-1", bom, tokens.Acesso},
		{"família ilegível", bom, bom, bom, "x", tokens.Acesso},
		{"e-mail pendente com subject ilegível", "abc", bom, bom, "", tokens.EmailPendente},
		{"e-mail pendente com loja ilegível", bom, bom, "zzz", "", tokens.EmailPendente},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			cl := claims{Familia: c.fid, TenantID: c.tid, LojaID: c.lid, EmailNaoConfirmado: c.finalidade == tokens.EmailPendente,
				RegisteredClaims: jwt.RegisteredClaims{Subject: c.sub, IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
					Audience: jwt.ClaimStrings{tokens.Aud(c.finalidade)}}}
			tk, err := s.chaves.Assinar(c.finalidade, cl)
			if err != nil {
				t.Fatal(err)
			}
			_, err = s.Verify(context.Background(), tk)
			var e *apperr.Error
			if !errors.As(err, &e) || e.Kind != apperr.KindUnauthorized || e.Msg != "Token inválido." {
				t.Fatalf("esperado 401 «Token inválido.», veio: %v", err)
			}
		})
	}
}

// Vazio onde pode faltar (loja e família de token antigo, família do e-mail pendente) segue como antes; só o texto ilegível falha.
func TestIdDoToken(t *testing.T) {
	bom := uuid.New()
	for _, c := range []struct {
		in string
		id uuid.UUID
		ok bool
	}{{"", uuid.Nil, true}, {bom.String(), bom, true}, {uuid.Nil.String(), uuid.Nil, true}, {"abc", uuid.Nil, false}, {" ", uuid.Nil, false}} {
		if id, ok := idDoToken(c.in); id != c.id || ok != c.ok {
			t.Errorf("idDoToken(%q) = %v, %v; esperado %v, %v", c.in, id, ok, c.id, c.ok)
		}
	}
}

func TestLerDesafioRecusaLojaIlegivel(t *testing.T) {
	s := NewService(nil, "segredo-de-teste-com-mais-de-32-caracteres")
	tenant, uid, loja := uuid.New(), uuid.New(), uuid.New()
	// loja válida e ausente seguem como antes
	for _, l := range []uuid.UUID{loja, uuid.Nil} {
		tk, err := s.assinarDesafio("codigo", tenant, uid, l, time.Minute, "hash", "", "")
		if err != nil {
			t.Fatal(err)
		}
		d, err := s.lerDesafio(tk, "codigo")
		if err != nil || d.loja != l {
			t.Fatalf("loja %v: %v %+v", l, err, d)
		}
	}
	cl := desafioClaims{Tipo: "codigo", Tenant: tenant.String(), Loja: "nao-e-id", Im: 1,
		RegisteredClaims: jwt.RegisteredClaims{Subject: uid.String(), Audience: jwt.ClaimStrings{"nitrous-2fa"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))}}
	tk, err := jwt.NewWithClaims(jwt.SigningMethodHS256, cl).SignedString(s.assin.desafio.Chave())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.lerDesafio(tk, "codigo"); err == nil {
		t.Fatal("desafio com loja ilegível não pode abrir")
	}
}
