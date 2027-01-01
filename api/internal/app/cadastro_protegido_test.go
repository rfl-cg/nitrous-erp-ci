package app_test

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/turnstile"
)

type turnstileFalso struct {
	aceita  string // token que a "Cloudflare" aceita
	acao    string // ação que ela devolve junto (padrão: cadastro; o formulário de leads usa «lead»)
	chamado atomic.Int32
}

func (f *turnstileFalso) Do(r *http.Request) (*http.Response, error) {
	f.chamado.Add(1)
	b, _ := io.ReadAll(r.Body)
	v, _ := url.ParseQuery(string(b))
	corpo := `{"success":false}`
	if v.Get("response") == f.aceita {
		acao := f.acao
		if acao == "" {
			acao = "cadastro"
		}
		corpo = `{"success":true,"action":"` + acao + `"}`
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(corpo))}, nil
}

func cadastroCom(h *harness, email, cnpj string, extra map[string]any) resp {
	corpo := map[string]any{"empresa": "Protegida", "nome": "Admin", "email": email, "senha": "senha-forte-123"}
	if cnpj != "" {
		corpo["cnpj"] = cnpj
	}
	for k, v := range extra {
		corpo[k] = v
	}
	return h.anon().do("POST", "/v1/auth/cadastro?modo=token", corpo)
}

// EMP-01: o mesmo e-mail e o mesmo CNPJ têm teto de cadastros por hora; o 429 leva Retry-After.
func TestCadastroLimiteEmailECNPJ(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteCadastroEmail = 2; c.LimiteCadastroCNPJ = 2 })
	cnpj := "11.222.333/0001-81"
	for i := 0; i < 2; i++ { // e-mails diferentes, mesmo CNPJ: o segundo ainda passa
		r := cadastroCom(h, fmt.Sprintf("cnpj%d-%d@nitrous.test", i, seq.Add(1)), cnpj, nil)
		if r.Status != 200 {
			t.Fatalf("cadastro %d: %d %s", i, r.Status, r.Body)
		}
	}
	r := cadastroCom(h, fmt.Sprintf("cnpj3-%d@nitrous.test", seq.Add(1)), cnpj, nil)
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("429 sem Retry-After")
	}
	// outro CNPJ e outro e-mail seguem livres
	expect(t, cadastroCom(h, fmt.Sprintf("livre-%d@nitrous.test", seq.Add(1)), "", nil), 200)

	// mesmo e-mail (maiúsculas não escapam): duas tentativas (e-mail já usado = 422) e a terceira cai no teto
	email := fmt.Sprintf("repetido-%d@nitrous.test", seq.Add(1))
	expect(t, cadastroCom(h, email, "", nil), 200)
	expect(t, cadastroCom(h, strings.ToUpper(email), "", nil), 422)
	expect(t, cadastroCom(h, email, "", nil), 429)
}

// EMP-01: teto por hora e por IP no cadastro (um contador só para todos os e-mails).
func TestCadastroLimiteIPPorHora(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteCadastroIPHora = 3 })
	for i := 0; i < 3; i++ {
		expect(t, cadastroCom(h, fmt.Sprintf("ip%d-%d@nitrous.test", i, seq.Add(1)), "", nil), 200)
	}
	r := cadastroCom(h, fmt.Sprintf("ip4-%d@nitrous.test", seq.Add(1)), "", nil)
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("429 sem Retry-After")
	}
}

// EMP-01: o reenvio do código e a troca do e-mail pendente têm teto por hora do IP, cada rota com o seu contador.
func TestReenvioCodigoLimiteIPPorHora(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteCadastroIPHora = 3 })
	c, _ := h.empresa("Reenvio Limite")
	for _, rota := range []string{"/v1/auth/email/reenviar", "/v1/auth/email/trocar"} {
		for i := 0; i < 3; i++ {
			if r := c.do("POST", rota, nil); r.Status == 429 {
				t.Fatalf("%s %d já limitado: %s", rota, i, r.Body)
			}
		}
		expect(t, c.do("POST", rota, nil), 429)
	}
}

// EMP-01: com o Turnstile desligado nada muda; ligado, o cadastro exige o token e a tela recebe a chave pública.
func TestCadastroTurnstile(t *testing.T) {
	h := setup(t)
	opcoes := h.anon().do("GET", "/v1/auth/opcoes", nil)
	expect(t, opcoes, 200)
	if v, ok := opcoes.M()["turnstile_site_key"]; ok && v != "" {
		t.Fatalf("Turnstile desligado não pode anunciar chave: %s", opcoes.Body)
	}
	expect(t, cadastroCom(h, fmt.Sprintf("sem-turnstile-%d@nitrous.test", seq.Add(1)), "", nil), 200) // sem token e sem desafio

	f := &turnstileFalso{aceita: "token-bom"}
	h.app.IAM.Turnstile = &turnstile.Verificador{SiteKey: "site-key-teste", Secret: "segredo-teste", Cliente: f}
	opcoes = h.anon().do("GET", "/v1/auth/opcoes", nil)
	if opcoes.M()["turnstile_site_key"] != "site-key-teste" {
		t.Fatalf("chave pública ausente: %s", opcoes.Body)
	}
	if strings.Contains(string(opcoes.Body), "segredo-teste") {
		t.Fatal("o segredo vazou para a tela")
	}
	email := func(p string) string { return fmt.Sprintf("%s-%d@nitrous.test", p, seq.Add(1)) }

	r := cadastroCom(h, email("sem-token"), "", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "turnstile_token") {
		t.Fatalf("erro deveria apontar o campo: %s", r.Body)
	}
	if f.chamado.Load() != 0 {
		t.Fatal("token vazio não deveria chamar a Cloudflare")
	}
	expect(t, cadastroCom(h, email("token-ruim"), "", map[string]any{"turnstile_token": "token-falso"}), 422)
	expect(t, cadastroCom(h, email("token-bom"), "", map[string]any{"turnstile_token": "token-bom"}), 200)
	if f.chamado.Load() != 2 {
		t.Fatalf("esperava 2 conferências, vieram %d", f.chamado.Load())
	}
}

// EMP-01: variações do mesmo e-mail (+etiqueta, pontos do Gmail, googlemail) caem no mesmo contador.
func TestCadastroLimiteEmailNormalizado(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteCadastroEmail = 2 })
	n := seq.Add(1)
	base := fmt.Sprintf("pessoa%d", n)
	expect(t, cadastroCom(h, base+"+a@nitrous.test", "", nil), 200)
	expect(t, cadastroCom(h, strings.ToUpper(base)+"+b@nitrous.test", "", nil), 200)
	expect(t, cadastroCom(h, base+"+c@nitrous.test", "", nil), 429)
	g := fmt.Sprintf("gm%dx", n)
	expect(t, cadastroCom(h, g[:2]+"."+g[2:]+"@gmail.com", "", nil), 200)
	expect(t, cadastroCom(h, g+"+z@googlemail.com", "", nil), 200)
	expect(t, cadastroCom(h, g+"@gmail.com", "", nil), 429)
}

// EMP-01: o mesmo destino não recebe códigos sem fim, mesmo vindos de endereços «diferentes» (+etiqueta) ou de outras contas.
func TestReenvioCodigoLimitePorDestino(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteCadastroEmail = 2 })
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	c, _ := empresaE11(h, "Pendente Destino")
	base := fmt.Sprintf("alvo%d", seq.Add(1))
	trocar := func(tag string) resp {
		return c.do("POST", "/v1/auth/email/trocar", map[string]string{"email": base + "+" + tag + "@nitrous.test", "senha_atual": senhaE11})
	}
	expect(t, trocar("a"), 200)
	expect(t, trocar("b"), 200)
	expect(t, trocar("c"), 429)
	if r := c.do("POST", "/v1/auth/email/trocar", map[string]string{"email": fmt.Sprintf("outro%d@nitrous.test", seq.Add(1)), "senha_atual": senhaE11}); r.Status != 200 {
		t.Fatalf("outro destino deveria seguir livre: %d %s", r.Status, r.Body)
	}
}
