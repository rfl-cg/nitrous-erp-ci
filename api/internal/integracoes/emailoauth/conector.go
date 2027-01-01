// Package emailoauth é o envio dos e-mails da empresa pela conta Gmail ou Outlook/Microsoft 365 dela (CON-09).
//
// A conexão é feita na Central de integrações (OAuth, conectores «gmail» e «outlook»), com escopos SÓ de envio:
//   - Google: gmail.send (mais openid e email, para saber qual é a conta; nenhum deles lê a caixa);
//   - Microsoft: Mail.Send e offline_access (mais openid e email, só para identificar a conta).
//
// Nunca se pede escopo de leitura (gmail.readonly, Mail.Read, Mail.ReadWrite…): por isso o Outlook não usa sessão de upload de
// anexo grande (exige rascunho) e o Gmail não consulta o perfil da caixa. Os tokens ficam cifrados no cofre da Central; o
// refresh_token nunca sai dali. O envio implementa mail.Sender, igual ao SMTP da empresa, e entra no Roteador como transporte
// externo: com a conta escolhida em «Enviar e-mails por», TODO e-mail da empresa sai por ela, sem cair em outro servidor se falhar.
package emailoauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

// Provedores (ids do catálogo da Central e valores de email_transporte.transporte).
const (
	Gmail   = "gmail"
	Outlook = "outlook"
)

// Escopos pedidos. Qualquer outro é um defeito: o teste conferirEscoposSoEnvio trava a lista.
const (
	EscopoGmailEnviar  = "https://www.googleapis.com/auth/gmail.send"
	EscopoGraphEnviar  = "Mail.Send"
	EscopoOfflineGraph = "offline_access"
)

var escoposGoogle = []string{EscopoGmailEnviar, "openid", "email"}
var escoposMicrosoft = []string{EscopoGraphEnviar, EscopoOfflineGraph, "openid", "email"}

// Config é o aplicativo do Nitrous no Google ou na Microsoft (client id e secret vêm do ambiente, nunca do repositório).
type Config struct {
	ClientID     string
	ClientSecret string
	// Tenant (só Microsoft): «common» aceita contas pessoais e de qualquer organização; padrão «common».
	Tenant string
	// Endereços: só mudam fora de produção, para o servidor falso dos testes.
	AuthURL, TokenURL, UserinfoURL string
	Producao                       bool
	HTTP                           *http.Client
	// Dormir existe para os testes (espera entre tentativas da renovação).
	Dormir func(time.Duration)
}

type spec struct {
	id, rota, nome      string
	microsoft           bool // Microsoft identity platform (locatário na URL, sem access_type, escopos na renovação)
	escopos             []string
	exigidos            []string // escopos que a pessoa não pode desmarcar na tela de consentimento
	msgEscopo           string
	auth, token, userin string
}

func (s spec) padrao(c Config) (auth, token, userinfo string) {
	auth, token, userinfo = s.auth, s.token, s.userin
	if s.microsoft {
		t := c.Tenant
		if t == "" {
			t = "common"
		}
		auth = strings.ReplaceAll(auth, "{tenant}", t)
		token = strings.ReplaceAll(token, "{tenant}", t)
	}
	if !c.Producao {
		if c.AuthURL != "" {
			auth = strings.TrimRight(c.AuthURL, "/") + "/authorize"
		}
		if c.TokenURL != "" {
			token = strings.TrimRight(c.TokenURL, "/") + "/token"
		}
		if c.UserinfoURL != "" {
			userinfo = strings.TrimRight(c.UserinfoURL, "/") + "/userinfo"
		}
	}
	return
}

var (
	specGoogle = spec{id: Gmail, rota: "gmail", nome: "Gmail", escopos: escoposGoogle, exigidos: []string{EscopoGmailEnviar},
		msgEscopo: "a permissão de enviar e-mails não foi concedida; autorize novamente e mantenha-a marcada",
		auth:      "https://accounts.google.com/o/oauth2/v2/auth", token: "https://oauth2.googleapis.com/token", userin: "https://openidconnect.googleapis.com/v1/userinfo"}
	specMicrosoft = spec{id: Outlook, rota: "outlook", nome: "Outlook", microsoft: true, escopos: escoposMicrosoft, exigidos: []string{EscopoGraphEnviar},
		msgEscopo: "a permissão de enviar e-mails não foi concedida; autorize novamente e mantenha-a marcada",
		auth:      "https://login.microsoftonline.com/{tenant}/oauth2/v2.0/authorize", token: "https://login.microsoftonline.com/{tenant}/oauth2/v2.0/token", userin: "https://graph.microsoft.com/oidc/userinfo"}
)

// Conector implementa integracoes.Conector e integracoes.ConectorOAuth para um dos dois provedores.
type Conector struct {
	sp   spec
	cfg  Config
	http *http.Client
}

var (
	_ integracoes.Conector      = (*Conector)(nil)
	_ integracoes.ConectorOAuth = (*Conector)(nil)
	_ integracoes.ConectorPKCE  = (*Conector)(nil)
)

// NovoGmail cria o conector do Gmail (Google OAuth).
func NovoGmail(cfg Config) *Conector { return novo(specGoogle, cfg) }

// NovoOutlook cria o conector do Outlook (Microsoft identity platform).
func NovoOutlook(cfg Config) *Conector { return novo(specMicrosoft, cfg) }

// EspecGoogle descreve outro serviço do Google que reaproveita o mesmo OAuth (a mesma troca de código, renovação e identificação da
// conta; CON-08: Agenda e Planilhas). Exigidos são os escopos que a pessoa não pode desmarcar: sem eles a conexão é recusada.
type EspecGoogle struct {
	ID, Rota, Nome string
	Escopos        []string
	Exigidos       []string
	MsgEscopo      string
}

// NovoGoogleAPI cria um conector do Google para um serviço que não é o Gmail, com o OAuth deste pacote.
func NovoGoogleAPI(cfg Config, e EspecGoogle) *Conector {
	return novo(spec{id: e.ID, rota: e.Rota, nome: e.Nome, escopos: e.Escopos, exigidos: e.Exigidos, msgEscopo: e.MsgEscopo,
		auth: specGoogle.auth, token: specGoogle.token, userin: specGoogle.userin}, cfg)
}

// EspecMicrosoft descreve outro serviço da Microsoft que reaproveita o mesmo OAuth do Outlook (CON-08/CRM-G14: Agenda). Mesmo aplicativo
// do Azure, outros escopos. Exigidos são os escopos que a pessoa não pode desmarcar: sem eles a conexão é recusada.
type EspecMicrosoft struct {
	ID, Rota, Nome string
	Escopos        []string
	Exigidos       []string
	MsgEscopo      string
}

// NovoMicrosoftAPI cria um conector da Microsoft para um serviço que não é o envio de e-mail, com o OAuth deste pacote.
func NovoMicrosoftAPI(cfg Config, e EspecMicrosoft) *Conector {
	return novo(spec{id: e.ID, rota: e.Rota, nome: e.Nome, microsoft: true, escopos: e.Escopos, exigidos: e.Exigidos, msgEscopo: e.MsgEscopo,
		auth: specMicrosoft.auth, token: specMicrosoft.token, userin: specMicrosoft.userin}, cfg)
}

func novo(sp spec, cfg Config) *Conector {
	h := cfg.HTTP
	if h == nil {
		h = rede.ClienteHostFixo(15 * time.Second)
	}
	return &Conector{sp: sp, cfg: cfg, http: h}
}

func (c *Conector) ID() string                  { return c.sp.id }
func (c *Conector) Campos() []integracoes.Campo { return nil }
func (c *Conector) Iniciar(context.Context, integracoes.IniciarEntrada) (string, error) {
	return "", integracoes.ErrSemOAuth
}
func (c *Conector) OAuthDisponivel() bool { return c.cfg.ClientID != "" && c.cfg.ClientSecret != "" }
func (c *Conector) RotaRetorno() string   { return c.sp.rota }

// Escopos devolve os escopos que o conector pede (para o teste de «só envio»).
func (c *Conector) Escopos() []string { return append([]string(nil), c.sp.escopos...) }

func (c *Conector) URLAutorizacao(state, redirect, ambiente string) string {
	return c.URLAutorizacaoPKCE(state, redirect, ambiente, "")
}

// URLAutorizacaoPKCE é a URLAutorizacao com o desafio PKCE (S256).
func (c *Conector) URLAutorizacaoPKCE(state, redirect, _, desafio string) string {
	auth, _, _ := c.sp.padrao(c.cfg)
	q := url.Values{"client_id": {c.cfg.ClientID}, "response_type": {"code"}, "redirect_uri": {redirect}, "state": {state}, "scope": {strings.Join(c.sp.escopos, " ")}}
	if !c.sp.microsoft {
		// offline devolve o refresh_token; consent força a tela, para ele vir também quando a conta já autorizou antes.
		q.Set("access_type", "offline")
		q.Set("prompt", "consent")
		q.Set("include_granted_scopes", "false")
	} else {
		q.Set("response_mode", "query")
		q.Set("prompt", "select_account")
	}
	if desafio != "" {
		q.Set("code_challenge", desafio)
		q.Set("code_challenge_method", "S256")
	}
	return auth + "?" + q.Encode()
}

type respToken struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expira  int64  `json:"expires_in"`
	Escopo  string `json:"scope"`
	Erro    string `json:"error"`
}

func (c *Conector) dormir(ctx context.Context, d time.Duration) error {
	if c.cfg.Dormir != nil {
		c.cfg.Dormir(d)
		return ctx.Err()
	}
	return espera.Dormir(ctx, d)
}

// pedirToken chama o endpoint de token. Na renovação, falha de rede, 5xx e 429 são tentadas de novo com espera crescente
// (250 ms, 750 ms); invalid_grant (revogado, senha trocada, conta removida) vira ErrReautorizar sem insistir.
func (c *Conector) pedirToken(ctx context.Context, form url.Values, renovacao bool) (respToken, error) {
	_, tokenURL, _ := c.sp.padrao(c.cfg)
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	recuos := []time.Duration{250 * time.Millisecond, 750 * time.Millisecond}
	var ultimo error
	for tentativa := 0; tentativa <= len(recuos); tentativa++ {
		if tentativa > 0 && c.dormir(ctx, recuos[tentativa-1]) != nil {
			break
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
		if err != nil {
			return respToken{}, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := c.http.Do(req)
		if err != nil {
			ultimo = fmt.Errorf("não foi possível comunicar com o %s", c.sp.nome)
			if ctx.Err() != nil || !renovacao {
				return respToken{}, ultimo
			}
			continue
		}
		corpo, _ := rede.LerResposta(resp, 1<<20) // corpo ilegível fica vazio: decide o status
		resp.Body.Close()
		var t respToken
		_ = json.Unmarshal(corpo, &t) //json:ok resposta do provedor: corpo torto deixa t vazio e o status decide
		switch {
		case resp.StatusCode == http.StatusOK && t.Access != "":
			return t, nil
		case resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests:
			ultimo = fmt.Errorf("o %s está indisponível agora (HTTP %d)", c.sp.nome, resp.StatusCode)
			if !renovacao {
				return respToken{}, ultimo
			}
			continue
		case renovacao && (t.Erro == "invalid_grant" || t.Erro == "invalid_client" || t.Erro == "unauthorized_client" || resp.StatusCode == http.StatusUnauthorized):
			return respToken{}, integracoes.ErrReautorizar
		default:
			return respToken{}, fmt.Errorf("o %s recusou a autorização (HTTP %d)", c.sp.nome, resp.StatusCode)
		}
	}
	return respToken{}, ultimo
}

func (c *Conector) credenciais(t respToken, antigoRefresh string) (integracoes.Credenciais, time.Time) {
	cred := integracoes.Credenciais{"access_token": t.Access}
	switch {
	case t.Refresh != "":
		cred["refresh_token"] = t.Refresh // a Microsoft entrega um novo a cada renovação; o Google, só na primeira vez
	case antigoRefresh != "":
		cred["refresh_token"] = antigoRefresh
	}
	var exp time.Time
	if t.Expira > 0 {
		exp = time.Now().Add(time.Duration(t.Expira) * time.Second)
	}
	return cred, exp
}

// temEscopoExigido confere o que o provedor de fato concedeu: a pessoa pode ter desmarcado a permissão na tela de consentimento.
func (c *Conector) temEscopoExigido(concedido string) bool {
	if concedido == "" {
		return true // a Microsoft pode omitir o campo quando concede tudo o que foi pedido
	}
	tem := strings.Fields(concedido)
	for _, alvo := range c.sp.exigidos {
		if !slices.ContainsFunc(tem, func(e string) bool {
			return strings.EqualFold(e, alvo) || strings.HasSuffix(strings.ToLower(e), "/"+strings.ToLower(alvo))
		}) {
			return false
		}
	}
	return true
}

func (c *Conector) TrocarCodigo(ctx context.Context, code, redirect, ambiente string) (integracoes.Credenciais, time.Time, error) {
	return c.TrocarCodigoPKCE(ctx, code, redirect, ambiente, "")
}

// TrocarCodigoPKCE é a TrocarCodigo com o code_verifier do desafio enviado na autorização.
func (c *Conector) TrocarCodigoPKCE(ctx context.Context, code, redirect, _, verificador string) (integracoes.Credenciais, time.Time, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}}
	if verificador != "" {
		form.Set("code_verifier", verificador)
	}
	t, err := c.pedirToken(ctx, form, false)
	if err != nil {
		return nil, time.Time{}, err
	}
	if !c.temEscopoExigido(t.Escopo) {
		return nil, time.Time{}, errors.New(c.sp.msgEscopo)
	}
	if t.Refresh == "" {
		return nil, time.Time{}, errors.New("o " + c.sp.nome + " não liberou o acesso contínuo; autorize novamente")
	}
	cred, exp := c.credenciais(t, "")
	return cred, exp, nil
}

func (c *Conector) Renovar(ctx context.Context, cred integracoes.Credenciais, _ string) (integracoes.Credenciais, time.Time, error) {
	if cred["refresh_token"] == "" {
		return nil, time.Time{}, integracoes.ErrReautorizar
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {cred["refresh_token"]}}
	if c.sp.microsoft {
		form.Set("scope", strings.Join(c.sp.escopos, " "))
	}
	t, err := c.pedirToken(ctx, form, true)
	if err != nil {
		return nil, time.Time{}, err
	}
	novo, exp := c.credenciais(t, cred["refresh_token"])
	return novo, exp, nil
}

// Testar identifica a conta pelo endpoint OpenID (escopos openid/email): não toca na caixa de e-mails.
func (c *Conector) Testar(ctx context.Context, cred integracoes.Credenciais, _ string) (integracoes.Teste, error) {
	if cred["access_token"] == "" {
		return integracoes.Teste{}, errors.New("sem acesso salvo; conecte a conta novamente")
	}
	_, _, userinfo := c.sp.padrao(c.cfg)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userinfo, nil)
	if err != nil {
		return integracoes.Teste{}, err
	}
	req.Header.Set("Authorization", "Bearer "+cred["access_token"])
	resp, err := c.http.Do(req)
	if err != nil {
		return integracoes.Teste{}, fmt.Errorf("não foi possível comunicar com o %s", c.sp.nome)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return integracoes.Teste{}, errors.New("o " + c.sp.nome + " recusou o acesso; conecte a conta novamente")
	}
	if resp.StatusCode != http.StatusOK {
		return integracoes.Teste{}, errors.New("o " + c.sp.nome + " não confirmou a conta (HTTP " + strconv.Itoa(resp.StatusCode) + ")")
	}
	var u struct {
		Email string `json:"email"`
		Nome  string `json:"name"`
	}
	if err := rede.LerJSON(resp.Body, 1<<16, &u); err != nil || !texto.EmailValido(strings.TrimSpace(u.Email)) {
		return integracoes.Teste{}, errors.New("não foi possível identificar o e-mail da conta; tente conectar novamente")
	}
	email := strings.ToLower(strings.TrimSpace(u.Email))
	return integracoes.Teste{ExtContaID: email, Apelido: email, Escopos: append([]string(nil), c.sp.exigidos...)}, nil
}
