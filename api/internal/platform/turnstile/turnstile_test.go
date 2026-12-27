package turnstile

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

type falso struct {
	resposta string
	status   int
	erro     error
	chamadas []url.Values
}

func (f *falso) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	v, _ := url.ParseQuery(string(b))
	f.chamadas = append(f.chamadas, v)
	if f.erro != nil {
		return nil, f.erro
	}
	st := f.status
	if st == 0 {
		st = 200
	}
	return &http.Response{StatusCode: st, Body: io.NopCloser(strings.NewReader(f.resposta))}, nil
}

func TestDesligadoAceitaTudo(t *testing.T) {
	if Novo("", "segredo") != nil || Novo("chave", "") != nil {
		t.Fatal("com só metade da configuração o verificador deve ficar desligado")
	}
	var v *Verificador
	if v.Ligado() || v.ChaveSite() != "" || v.Verificar(context.Background(), "", "") != nil {
		t.Fatal("verificador nulo deve aceitar sem conferir")
	}
}

func TestVerificar(t *testing.T) {
	f := &falso{resposta: `{"success":true,"action":"cadastro","hostname":"app.nitrous.test"}`}
	v := Novo("chave-publica", "segredo")
	v.Cliente = f
	if !v.Ligado() || v.ChaveSite() != "chave-publica" {
		t.Fatal("verificador deveria estar ligado")
	}
	if err := v.Verificar(context.Background(), "token-ok", "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	if got := f.chamadas[0]; got.Get("secret") != "segredo" || got.Get("response") != "token-ok" || got.Get("remoteip") != "203.0.113.9" {
		t.Fatalf("pedido à Cloudflare errado: %v", got)
	}

	// token vazio nem chega à Cloudflare
	n := len(f.chamadas)
	if err := v.Verificar(context.Background(), "  ", ""); !campo(err, "turnstile_token") || len(f.chamadas) != n {
		t.Fatalf("token vazio: %v (chamadas %d)", err, len(f.chamadas))
	}
	// recusado pela Cloudflare
	f.resposta = `{"success":false,"error-codes":["invalid-input-response"]}`
	if err := v.Verificar(context.Background(), "ruim", ""); !campo(err, "turnstile_token") {
		t.Fatalf("token recusado deveria dar erro de campo: %v", err)
	}
	// token de outra ação ou de outro site
	f.resposta = `{"success":true,"action":"login","hostname":"app.nitrous.test"}`
	if err := v.Verificar(context.Background(), "x", ""); !campo(err, "turnstile_token") {
		t.Fatalf("ação errada deveria ser recusada: %v", err)
	}
	v.Hostname = "app.nitrous.test"
	f.resposta = `{"success":true,"action":"cadastro","hostname":"outro.site"}`
	if err := v.Verificar(context.Background(), "x", ""); !campo(err, "turnstile_token") {
		t.Fatalf("domínio errado deveria ser recusado: %v", err)
	}
	f.resposta = `{"success":true,"action":"cadastro","hostname":"APP.nitrous.test"}`
	if err := v.Verificar(context.Background(), "x", ""); err != nil {
		t.Fatalf("domínio igual (sem caixa) deveria passar: %v", err)
	}
	// falha de rede e resposta ruim fecham a porta
	f.erro = io.ErrUnexpectedEOF
	assertIndisponivel(t, v.Verificar(context.Background(), "x", ""))
	f.erro, f.status = nil, 500
	assertIndisponivel(t, v.Verificar(context.Background(), "x", ""))
	f.status, f.resposta = 200, `não é json`
	assertIndisponivel(t, v.Verificar(context.Background(), "x", ""))
}

func campo(err error, nome string) bool {
	e, ok := apperr.As(err)
	return ok && e.Kind == apperr.KindInvalid && e.Fields[nome] != ""
}

func assertIndisponivel(t *testing.T, err error) {
	t.Helper()
	if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindUnavailable {
		t.Fatalf("esperava 503 (porta fechada), veio %v", err)
	}
}

// Segredo errado ou pane da Cloudflare não vira «você é um robô»: fecha a porta com 503 (e vai para o Sentry).
func TestSegredoErradoViraIndisponivel(t *testing.T) {
	for _, codigo := range []string{"invalid-input-secret", "missing-input-secret", "internal-error"} {
		v := Novo("chave-publica", "segredo")
		v.Cliente = &falso{resposta: `{"success":false,"error-codes":["` + codigo + `"]}`}
		var e *apperr.Error
		if err := v.Verificar(context.Background(), "token", ""); !errors.As(err, &e) || e.Kind != apperr.KindUnavailable {
			t.Errorf("%s: esperava indisponível, veio %v", codigo, err)
		}
	}
}

// CRM-G10: cada widget tem a sua ação; o token do cadastro não vale no formulário de leads e vice-versa.
func TestVerificarAcaoDoFormularioDeLeads(t *testing.T) {
	f := &falso{resposta: `{"success":true,"action":"lead"}`}
	v := Novo("chave-publica", "segredo")
	v.Cliente = f
	if err := v.VerificarAcao(context.Background(), "token", "", AcaoLead); err != nil {
		t.Fatalf("token da ação lead deveria passar: %v", err)
	}
	if err := v.Verificar(context.Background(), "token", ""); !campo(err, "turnstile_token") {
		t.Fatalf("token de lead não pode valer no cadastro: %v", err)
	}
	f.resposta = `{"success":true,"action":"cadastro"}`
	if err := v.VerificarAcao(context.Background(), "token", "", AcaoLead); !campo(err, "turnstile_token") {
		t.Fatalf("token do cadastro não pode valer no formulário de leads: %v", err)
	}
	var nulo *Verificador
	if err := nulo.VerificarAcao(context.Background(), "", "", AcaoLead); err != nil {
		t.Fatalf("desligado aceita tudo: %v", err)
	}
}
