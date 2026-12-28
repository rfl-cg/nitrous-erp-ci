// Package turnstile confere o desafio Cloudflare Turnstile do cadastro público (EMP-01). Sem chave e segredo
// configurados, o verificador é nulo e a conferência fica desligada: nada muda para quem usa o sistema.
package turnstile

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/rede"
)

// URLVerificacao é o endpoint de conferência da Cloudflare.
const URLVerificacao = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// MaxToken é o tamanho máximo aceito do token (a Cloudflare documenta 2048 caracteres).
const MaxToken = 2048

// Acao é a ação do widget do cadastro (data-action); a conferência recusa token de outra ação.
const Acao = "cadastro"

// AcaoLead é a ação do widget do formulário público de leads (CRM-G10): um token do cadastro não vale no formulário e vice-versa.
const AcaoLead = "lead"

// Cliente é o que o verificador usa para falar com a Cloudflare; os testes trocam por um falso.
type Cliente interface {
	Do(*http.Request) (*http.Response, error)
}

// Verificador confere tokens do Turnstile. O valor nulo (nil) significa "desligado".
type Verificador struct {
	SiteKey string
	Secret  string
	// Hostname, quando preenchido, é o domínio em que o widget foi resolvido (o da URL do app); a Cloudflare o devolve na
	// conferência e um token de outro site é recusado.
	Hostname string
	URL      string  // padrão URLVerificacao
	Cliente  Cliente // padrão: cliente HTTP só para destinos públicos, com prazo de 8 s
}

// Novo devolve o verificador ligado, ou nil quando falta a chave do site ou o segredo.
func Novo(siteKey, secret string) *Verificador {
	siteKey, secret = strings.TrimSpace(siteKey), strings.TrimSpace(secret)
	if siteKey == "" || secret == "" {
		return nil
	}
	return &Verificador{SiteKey: siteKey, Secret: secret}
}

// Ligado diz se a conferência está ativa (seguro com receptor nulo).
func (v *Verificador) Ligado() bool { return v != nil }

// ChaveSite devolve a chave pública para a tela ("" com a conferência desligada).
func (v *Verificador) ChaveSite() string {
	if v == nil {
		return ""
	}
	return v.SiteKey
}

var msgDesafio = "Confirme que você não é um robô para continuar."

// Verificar confere o token com a Cloudflare. Desligado, aceita tudo. Token vazio ou recusado vira erro de validação no
// campo turnstile_token; falha de rede ou resposta ilegível fecha a porta (503), sem aceitar o cadastro.
func (v *Verificador) Verificar(ctx context.Context, token, ip string) error {
	return v.VerificarAcao(ctx, token, ip, Acao)
}

// VerificarAcao é o Verificar para outro widget (data-action): só o token resolvido com a mesma ação passa.
func (v *Verificador) VerificarAcao(ctx context.Context, token, ip, acao string) error {
	if v == nil {
		return nil
	}
	token = strings.TrimSpace(token)
	if token == "" || len(token) > MaxToken {
		return apperr.Invalid(map[string]string{"turnstile_token": msgDesafio})
	}
	form := url.Values{"secret": {v.Secret}, "response": {token}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	alvo := v.URL
	if alvo == "" {
		alvo = URLVerificacao
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, alvo, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cli := v.Cliente
	if cli == nil {
		cli = rede.Politica{}.Cliente(8 * time.Second)
	}
	resp, err := cli.Do(req)
	if err != nil {
		return indisponivel(ctx, err)
	}
	defer resp.Body.Close()
	var out struct {
		Success  bool     `json:"success"`
		Hostname string   `json:"hostname"`
		Action   string   `json:"action"`
		Erros    []string `json:"error-codes"`
	}
	if resp.StatusCode != http.StatusOK {
		return indisponivel(ctx, fmt.Errorf("turnstile: resposta %d", resp.StatusCode))
	}
	if err := rede.LerJSON(resp.Body, 64<<10, &out); err != nil {
		return indisponivel(ctx, fmt.Errorf("turnstile: resposta ilegível: %w", err))
	}
	// segredo errado ou falha da própria Cloudflare não é culpa de quem preenche: sem isto, um segredo trocado recusaria
	// todo cadastro como «robô» e ninguém seria avisado
	for _, c := range out.Erros {
		if c == "missing-input-secret" || c == "invalid-input-secret" || c == "internal-error" {
			return indisponivel(ctx, fmt.Errorf("turnstile: %s", c))
		}
	}
	if !out.Success || out.Action != acao || (v.Hostname != "" && !strings.EqualFold(out.Hostname, v.Hostname)) {
		return apperr.Invalid(map[string]string{"turnstile_token": msgDesafio})
	}
	return nil
}

// indisponivel avisa o Sentry (a porta fechada barra cadastro de verdade) e devolve o 503 com a causa guardada para o log.
func indisponivel(ctx context.Context, causa error) error {
	observ.Falha(ctx, "turnstile", causa)
	return apperr.IndisponivelCausa("Não foi possível conferir o desafio de segurança agora. Tente novamente em instantes.", 10*time.Second, causa)
}
