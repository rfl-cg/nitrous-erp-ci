package iam

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/rede"
	tk "nitrous/api/internal/platform/token"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/seguranca"
)

// OAuth implementa somente clientes públicos, code + S256 e refresh rotativo.
// As mutações de credenciais são serializadas pela concessão; erros de replay
// são devolvidos DEPOIS do commit, preservando a revogação da família.
type OAuth struct {
	IAM               *Service
	PublicURL, AppURL string
	registros         *limite.Limitador // cadastros por IP no dia (SEG-14); em memória, como os demais limites
}

// MaxRegistrosOAuthPorIPDia é o teto de clientes que um mesmo IP cadastra por dia em /oauth/register: o cadastro é aberto (antes do
// login) e a tabela não guarda o IP, então o teto vive no contador em memória. O 31º do dia recebe 429.
const MaxRegistrosOAuthPorIPDia = 30

func NewOAuth(s *Service, public, app string) *OAuth {
	if public == "" {
		public = "http://localhost:8080"
	}
	if app == "" {
		app = "http://localhost:5173"
	}
	reg := limite.NovoLimitador(MaxRegistrosOAuthPorIPDia, 24*time.Hour)
	reg.Teto = 50000 // IPs distintos na memória
	return &OAuth{IAM: s, PublicURL: strings.TrimRight(public, "/"), AppURL: strings.TrimRight(app, "/"), registros: reg}
}
func (o *OAuth) Resource() string { return o.PublicURL + "/mcp" }

type OAuthError struct{ Code, Description string }

func (e *OAuthError) Error() string { return e.Description }
func oe(code, message string) error { return &OAuthError{code, message} }

type OAuthClient struct {
	ID        uuid.UUID `json:"client_id"`
	Nome      string    `json:"client_name"`
	Redirects []string  `json:"redirect_uris"`
	Auth      string    `json:"token_endpoint_auth_method"`
}

// regrasRetornoOAuth: https (http só em localhost, 127.0.0.1 ou ::1), com servidor, sem usuário nem fragmento, até 2 048 bytes.
var regrasRetornoOAuth = rede.Regras{SoHTTPS: true, HTTPLocal: true, ExigeHost: true, SemUsuario: true, SemFragmento: true, MaxBytes: 2048}

// metadadosClienteValidos confere o nome (1 a 120 caracteres, runas e não bytes: ROB-118), de 1 a 10 URLs de retorno e a autenticação none.
func metadadosClienteValidos(c OAuthClient) bool {
	n := utf8.RuneCountInString(c.Nome)
	return n >= 1 && n <= 120 && len(c.Redirects) >= 1 && len(c.Redirects) <= 10 && (c.Auth == "" || c.Auth == "none")
}

func (o *OAuth) Registrar(ctx context.Context, c OAuthClient) (OAuthClient, error) {
	c.Nome = strings.TrimSpace(c.Nome)
	if !metadadosClienteValidos(c) {
		return c, oe("invalid_client_metadata", "Informe nome, até dez URLs e autenticação none.")
	}
	for _, v := range c.Redirects {
		if _, motivo := rede.ValidarURL(v, regrasRetornoOAuth); motivo != rede.URLOk {
			return c, oe("invalid_redirect_uri", "URL de retorno inválida.")
		}
	}
	c.ID = uuid.Must(uuid.NewV7())
	c.Auth = "none"
	err := o.IAM.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `INSERT INTO oauth_clients(id,nome,redirect_uris) VALUES($1,$2,$3)`, c.ID, c.Nome, c.Redirects)
		return e
	})
	return c, err
}

// escoposDoTexto é o único leitor de `scope` do servidor (authorize, consentimento, token e refresh), na gramática do RFC 6749 §3.3:
// nomes feitos de %x21, %x23-5B e %x5D-7E separados pelo espaço (0x20; repetido vale). Tab, quebra de linha, NBSP e afins são recusados:
// senão a tela e o servidor poderiam ler o mesmo texto de jeitos diferentes. Devolve a lista sem repetição, na ordem do texto.
func escoposDoTexto(s string) ([]string, error) {
	foraDaGramatica := func(r rune) bool { return r != ' ' && (r < 0x21 || r > 0x7e || r == '"' || r == '\\') }
	if strings.ContainsFunc(s, foraDaGramatica) {
		return nil, oe("invalid_scope", "Escopo mal formado.")
	}
	var out []string
	for _, e := range strings.Fields(s) {
		if _, ok := perms.Escopos[e]; !ok || e == "automacao" {
			return nil, oe("invalid_scope", "Escopo desconhecido.")
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out, nil
}

type OAuthPedido struct {
	ClientID     string `json:"client_id"`
	RedirectURI  string `json:"redirect_uri"`
	ResponseType string `json:"response_type"`
	Challenge    string `json:"code_challenge"`
	Method       string `json:"code_challenge_method"`
	State        string `json:"state"`
	Scope        string `json:"scope"`
	Resource     string `json:"resource"`
}

func (o *OAuth) Validar(ctx context.Context, p OAuthPedido) (OAuthClient, []string, error) {
	var c OAuthClient
	id, err := uuid.Parse(p.ClientID)
	if err != nil || id.String() != p.ClientID {
		return c, nil, oe("invalid_request", "Cliente ou URL de retorno inválido.")
	}
	err = o.IAM.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id,nome,redirect_uris FROM oauth_clients WHERE id=$1`, id).Scan(&c.ID, &c.Nome, &c.Redirects)
	})
	if err != nil || !slices.Contains(c.Redirects, p.RedirectURI) {
		return c, nil, oe("invalid_request", "Cliente ou URL de retorno inválido.")
	}
	if p.ResponseType != "code" {
		return c, nil, oe("unsupported_response_type", "Use authorization code.")
	}
	challenge, e := base64.RawURLEncoding.DecodeString(p.Challenge)
	if p.Method != "S256" || e != nil || len(challenge) != 32 || len(p.Challenge) != 43 || p.State == "" || len(p.State) > 2048 {
		return c, nil, oe("invalid_request", "PKCE S256 e state são obrigatórios.")
	}
	if p.Resource != o.Resource() {
		return c, nil, oe("invalid_target", "Recurso inválido.")
	}
	scope, err := escoposDoTexto(p.Scope)
	if err != nil {
		return c, nil, err
	}
	if len(scope) == 0 {
		scope = []string{"mcp:read"}
	}
	return c, scope, nil
}

// acessoAtual é compartilhado com o OAuth, usando as mesmas regras do login.
func (s *Service) acessoAtual(ctx context.Context, q consultador, uid, lid uuid.UUID, canal string) (usuarioSessao, error) {
	u, err := s.acessoDaSessao(ctx, q, uid, lid, true, false, uuid.Nil, canal)
	if err == nil && !u.emailConfirmado {
		return u, apperr.EmailNaoConfirmado()
	}
	return u, err
}

// acessoDaSessao: com exigeAtiva=false, a loja inativada continua valendo (a sessão já aberta nela segue lendo).
func (s *Service) acessoDaSessao(ctx context.Context, q consultador, uid, lid uuid.UUID, exigeAtiva, confereFamilia bool, familia uuid.UUID, canal string) (usuarioSessao, error) {
	u, e := s.carregarSessao(ctx, q, uid, lid, exigeAtiva, confereFamilia, familia)
	if errors.Is(e, pgx.ErrNoRows) {
		return u, apperr.Unauthorized("Usuário inválido.")
	}
	if e != nil {
		return u, e // falha do banco não é sessão expirada
	}
	if e = s.checarAcesso(ctx, u); e != nil {
		return u, e
	}
	if !u.temLoja {
		return u, apperr.SemAcessoLoja()
	}
	// PERM-22: grupos adicionais, restrições e ajustes por pessoa. Só a empresa com algum módulo em sombra ou ativo paga a leitura (e só
	// quando a versão muda: platform/acesso guarda a projeção); as demais seguem só com o grupo principal, como sempre.
	if u.acessoModos != nil {
		proj, err := acesso.ProjecaoDaPessoa(ctx, q, u.tenantID, u.id, u.politicaVersao, u.acessoVersao, u.acessoModos, u.perms, s.Now())
		if err != nil {
			return u, err
		}
		u.perms, u.permsNega, u.permsNovas = proj.Perms, proj.Nega, proj.Novas
		if err := s.conferirContextoDosGrupos(ctx, proj.Contexto, &u, lid, canal); err != nil {
			return u, err
		}
		if acesso.ModoEm(u.acessoModos, "ia") != acesso.ModoCompat {
			u.perfilIA, err = acesso.LerPerfilIA(ctx, q, u.tenantID, u.id, lid, s.Now())
			if err != nil {
				return u, err
			}
			if canal == acesso.CanalMCP {
				if _, err := acesso.ConferirCanalMCP(authctx.Principal{TenantID: u.tenantID, UserID: u.id, Tipo: "usuario", AcessoModos: u.acessoModos}, u.perfilIA, lid); err != nil {
					return u, err
				}
			}
		}
		// PERM-17: as restrições de campo (mascarar, ocultar) da pessoa, só com o módulo de alguma classe fora do compat.
		u.campos, err = acesso.CamposDaPessoa(ctx, q, authctx.Principal{TenantID: u.tenantID, UserID: u.id, AcessoModos: u.acessoModos, PoliticaVersao: u.politicaVersao, AcessoVersao: u.acessoVersao}, u.id, s.Now())
		if err != nil {
			return u, err
		}
	}
	return u, nil
}

// OAuthSolicitacao é o pedido validado que a tela «Permitir» mostra: os escopos saem daqui, já lidos pelo servidor, nunca do texto
// do endereço.
type OAuthSolicitacao struct {
	OAuthClient
	Escopos []string `json:"escopos" doc:"Escopos que o aplicativo pede, já verificados"`
}

type OAuthConsentimento struct {
	Pedido   OAuthPedido `json:"pedido"`
	LojaID   uuid.UUID   `json:"loja_id"`
	Permitir bool        `json:"permitir"`
	// Escopos é o que a pessoa concede, sempre uma parte do que o aplicativo pediu (RFC 6749 §3.3): a tela manda só `mcp:read` em «Só
	// consultar». Sem o campo, concede o pedido inteiro.
	Escopos []string `json:"escopos,omitempty" required:"false" minItems:"1" maxItems:"10" doc:"Parte dos escopos pedidos que a pessoa concede; sem o campo, concede o pedido inteiro"`
	// Prova2FA é o comprovante de /auth/2fa/oauth: exigido de quem tem a verificação em duas etapas ligada (ou exigida pelo grupo).
	Prova2FA string `json:"prova_2fa,omitempty" required:"false" writeOnly:"true"`
}

// escoposConcedidos é o que a pessoa escolheu conceder dentre o que o aplicativo pediu: nunca mais que o pedido (RFC 6749 §3.3).
// escolhidos nil é o pedido inteiro. A saída mantém a ordem do pedido.
func escoposConcedidos(pedidos, escolhidos []string) ([]string, error) {
	if escolhidos == nil {
		return pedidos, nil
	}
	fora := func(s string) bool { return !slices.Contains(pedidos, s) }
	if len(escolhidos) == 0 || slices.ContainsFunc(escolhidos, fora) {
		return nil, apperr.Invalid(map[string]string{"escopos": "Escolha apenas o que o aplicativo pediu."})
	}
	return slices.DeleteFunc(slices.Clone(pedidos), func(s string) bool { return !slices.Contains(escolhidos, s) }), nil
}

type OAuthRedirect struct {
	URL string `json:"url"`
}

func (o *OAuth) Consentir(ctx context.Context, in OAuthConsentimento) (OAuthRedirect, error) {
	if p := authctx.Atual(ctx); p.EmailNaoConfirmado {
		return OAuthRedirect{}, apperr.EmailNaoConfirmado()
	}
	c, scopes, e := o.Validar(ctx, in.Pedido)
	if e != nil {
		return OAuthRedirect{}, apperr.Invalid(map[string]string{"pedido": e.Error()})
	}
	p, ok := authctx.From(ctx)
	if !ok || p.Tipo != "usuario" {
		return OAuthRedirect{}, apperr.Unauthorized("Faça login.")
	}
	u, _ := url.Parse(in.Pedido.RedirectURI)
	q := u.Query()
	q.Del("code")
	q.Del("error")
	q.Del("error_description")
	q.Set("state", in.Pedido.State)
	if !in.Permitir {
		q.Set("error", "access_denied")
		u.RawQuery = q.Encode()
		return OAuthRedirect{u.String()}, nil
	}
	if scopes, e = escoposConcedidos(scopes, in.Escopos); e != nil {
		return OAuthRedirect{}, e
	}
	code := "nkc_" + randToken(32)
	id := uuid.Must(uuid.NewV7())
	e = o.IAM.db.Tx(ctx, func(tx pgx.Tx) error {
		// A loja pedida (em geral a atual da sessão) pode ter sido inativada: só nesse caso, e se o usuário a tem em
		// user_lojas, usa a primeira loja ativa dele (por nome, como no resto do IAM). Qualquer outro caso segue como antes.
		lojaSolicitada := in.LojaID
		var inativa bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_lojas ul JOIN lojas l ON l.id=ul.loja_id WHERE ul.user_id=$1 AND l.id=$2 AND NOT l.ativo)`, p.UserID, in.LojaID).Scan(&inativa); err != nil {
			return err
		}
		if inativa {
			ativas, err := perms.LojasAtivasDoUsuario(ctx, tx, p.UserID)
			if err != nil {
				return err
			}
			if len(ativas) == 0 {
				return apperr.SemAcessoLoja()
			}
			in.LojaID = ativas[0]
		}
		user, e := o.IAM.acessoAtual(ctx, tx, p.UserID, in.LojaID, acesso.CanalMCP)
		if e != nil {
			return e
		}
		if user.tenantID != p.TenantID {
			return apperr.Forbidden("Empresa inválida.")
		}
		if e = o.IAM.conferirProvaOAuth(ctx, tx, p.UserID, in.Prova2FA, in.Pedido.ClientID, in.Pedido.Challenge); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO oauth_concessoes(id,tenant_id,client_id,user_id,loja_id,escopos,resource,app_nome) VALUES($1,app_tenant(),$2,$3,$4,$5,$6,$7)`, id, c.ID, p.UserID, in.LojaID, scopes, o.Resource(), c.Nome)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO oauth_codigos(id,tenant_id,concessao_id,hash,redirect_uri,challenge,expires_at) VALUES($1,app_tenant(),$2,$3,$4,$5,$6)`, uuid.Must(uuid.NewV7()), id, sha(code), in.Pedido.RedirectURI, in.Pedido.Challenge, o.IAM.Now().Add(time.Minute))
		if e != nil {
			return e
		}
		if err := audit.Log(ctx, tx, "oauth_conexao", id, "autorizada", map[string]any{"aplicativo": c.Nome, "escopos": scopes, "loja_id": in.LojaID, "loja_solicitada": lojaSolicitada, "retorno": u.Host}); err != nil {
			return err
		}
		_, e = seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: seguranca.ConexaoMCPCriada, Chave: "conexao:" + id.String(), UserID: p.UserID, IP: authctx.IP(ctx),
			Titulo: "Aplicativo conectado ao MCP: " + c.Nome, Texto: fmt.Sprintf("%s autorizou o aplicativo «%s» a acessar a empresa (%s). Revogue em Conexões se não reconhecer.", p.Nome, c.Nome, strings.Join(scopes, " e ")),
			Detalhe: map[string]any{"aplicativo": c.Nome, "escopos": scopes}})
		return e
	})
	if e != nil {
		return OAuthRedirect{}, e
	}
	q.Set("code", code)
	u.RawQuery = q.Encode()
	return OAuthRedirect{u.String()}, nil
}

type OAuthTokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Type    string `json:"token_type"`
	Expires int    `json:"expires_in"`
	Scope   string `json:"scope"`
}

func (o *OAuth) Trocar(ctx context.Context, v url.Values) (OAuthTokens, error) {
	var out OAuthTokens
	var failure error
	grant := v.Get("grant_type")
	table, token := "oauth_codigos", v.Get("code")
	if grant == "refresh_token" {
		table, token = "oauth_tokens", v.Get("refresh_token")
	} else if grant != "authorization_code" {
		return out, oe("unsupported_grant_type", "Use code ou refresh.")
	}
	if v.Get("resource") != o.Resource() {
		return out, oe("invalid_target", "Recurso inválido.")
	}
	// A recusa do `scope` só vale depois da conferência de reúso: a credencial já usada revoga a família, venha o `scope` que vier.
	requestedScopes, erroEscopo := escoposDoTexto(v.Get("scope"))
	e := o.IAM.db.SysTx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		// Nome de tabela vem exclusivamente das duas constantes acima.
		if e := tx.QueryRow(ctx, `SELECT concessao_id FROM `+table+` WHERE hash=$1`, sha(token)).Scan(&id); e != nil {
			failure = oe("invalid_grant", "Credencial inválida.")
			return nil
		}
		var tid, uid, lid uuid.UUID
		var client, resource string
		var scopes []string
		var revoked *time.Time
		if e := tx.QueryRow(ctx, `SELECT tenant_id,user_id,loja_id,client_id::text,resource,escopos,revoked_at FROM oauth_concessoes WHERE id=$1 FOR UPDATE`, id).Scan(&tid, &uid, &lid, &client, &resource, &scopes, &revoked); e != nil {
			return e
		}
		if client != v.Get("client_id") || resource != v.Get("resource") || revoked != nil {
			failure = oe("invalid_grant", "Concessão inválida.")
			return nil
		}
		var hash string
		var expires time.Time
		var used *time.Time
		var redirect, challenge, tipo string
		query := `SELECT hash,expires_at,used_at,redirect_uri,challenge FROM oauth_codigos WHERE hash=$1`
		if grant == "refresh_token" {
			query = `SELECT hash,expires_at,used_at,tipo,'' FROM oauth_tokens WHERE hash=$1`
		}
		if e := tx.QueryRow(ctx, query, sha(token)).Scan(&hash, &expires, &used, &redirect, &challenge); e != nil {
			if errors.Is(e, pgx.ErrNoRows) {
				failure = oe("invalid_grant", "Credencial inválida.")
				return nil
			}
			return e // falha do banco: 503 (ROB-02)
		}
		if grant == "refresh_token" {
			tipo = redirect
			if tipo != "refresh" {
				failure = oe("invalid_grant", "Refresh inválido.")
				return nil
			}
		}
		// defesa em profundidade: o outro lado é sha(...) e nunca é vazio; o vazio aqui recusa antes da comparação.
		if hash == "" || !tk.Igual(hash, sha(token)) {
			failure = oe("invalid_grant", "Credencial inválida.")
			return nil
		}
		if used != nil {
			failure = oe("invalid_grant", "Credencial já utilizada; família revogada.")
			if _, e := tx.Exec(ctx, `UPDATE oauth_concessoes SET revoked_at=now() WHERE id=$1`, id); e != nil {
				return e
			}
			return audit.LogSys(ctx, tx, atorAplicativo(tid, uid, lid), "oauth_conexao", id, "revogada_por_reuso")
		}
		// O refresh preserva o consentimento: o `scope` do pedido de token nunca muda o que é emitido. Basta que ele inclua tudo o que foi
		// concedido; o que passa disso é ignorado (RFC 6749 §3.3 e §6), senão o cliente que repete o pedido original numa conexão só de
		// leitura cairia quando o access vencesse. Deixar de fora parte do concedido é recusado: para isso, consentir de novo.
		if erroEscopo != nil {
			failure = erroEscopo
			return nil
		}
		if len(requestedScopes) > 0 {
			for _, scope := range scopes {
				if !slices.Contains(requestedScopes, scope) {
					failure = oe("invalid_scope", "Renove com os escopos originais ou autorize novamente.")
					return nil
				}
			}
		}
		if !expires.After(o.IAM.Now()) {
			failure = oe("invalid_grant", "Credencial expirada.")
			return nil
		}
		if grant == "authorization_code" {
			verifier := v.Get("code_verifier")
			h := sha256.Sum256([]byte(verifier))
			got := base64.RawURLEncoding.EncodeToString(h[:])
			valid := len(verifier) >= 43 && len(verifier) <= 128
			for _, r := range verifier {
				if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~", r) {
					valid = false
				}
			}
			// defesa em profundidade: o outro lado é sha(...) e nunca é vazio; o vazio aqui recusa antes da comparação.
			if !valid || redirect != v.Get("redirect_uri") || challenge == "" || !tk.Igual(got, challenge) {
				failure = oe("invalid_grant", "PKCE ou retorno inválido.")
				return nil
			}
		}
		if _, e := o.IAM.acessoAtual(ctx, tx, uid, lid, acesso.CanalMCP); e != nil {
			if apperr.EhInfra(e) {
				return e // falha do banco não é «acesso indisponível» (ROB-02): o cliente tenta o refresh de novo
			}
			failure = oe("invalid_grant", "Acesso do usuário indisponível.")
			return nil
		}
		if _, e := tx.Exec(ctx, `UPDATE `+table+` SET used_at=now() WHERE hash=$1`, hash); e != nil {
			return e
		}
		out = OAuthTokens{"nko_" + randToken(32), "nkr_" + randToken(32), "Bearer", 900, strings.Join(scopes, " ")}
		for _, t := range []struct {
			token, tipo string
			ttl         time.Duration
		}{{out.Access, "access", 15 * time.Minute}, {out.Refresh, "refresh", 30 * 24 * time.Hour}} {
			if _, e := tx.Exec(ctx, `INSERT INTO oauth_tokens(id,tenant_id,concessao_id,hash,tipo,expires_at) VALUES($1,$2,$3,$4,$5,$6)`, uuid.Must(uuid.NewV7()), tid, id, sha(t.token), t.tipo, o.IAM.Now().Add(t.ttl)); e != nil {
				return e
			}
		}
		return nil
	})
	if e != nil {
		return OAuthTokens{}, o.IAM.indisponivelSeInfra(ctx, "iam.oauth_trocar", e)
	}
	return out, failure
}
func (o *OAuth) Verificar(ctx context.Context, token string) (authctx.Principal, error) {
	if !strings.HasPrefix(token, "nko_") {
		return o.IAM.VerificarChave(ctx, token)
	}
	var p authctx.Principal
	e := o.IAM.db.SysTx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		var hash, resource, app string
		var scopes []string
		e := tx.QueryRow(ctx, `SELECT c.id,c.tenant_id,c.user_id,c.loja_id,c.resource,c.app_nome,c.escopos,t.hash FROM oauth_tokens t JOIN oauth_concessoes c ON c.id=t.concessao_id WHERE t.hash=$1 AND t.tipo='access' AND t.expires_at>$2 AND c.revoked_at IS NULL`, sha(token), o.IAM.Now()).Scan(&id, &p.TenantID, &p.UserID, &p.LojaID, &resource, &app, &scopes, &hash)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e // falha do banco não é token inválido (ROB-02)
		}
		// defesa em profundidade: o outro lado é sha(...) e nunca é vazio; o vazio aqui recusa antes da comparação.
		if e != nil || resource != o.Resource() || hash == "" || !tk.Igual(hash, sha(token)) {
			return apperr.Unauthorized("Token OAuth inválido.")
		}
		u, e := o.IAM.acessoAtual(ctx, tx, p.UserID, p.LojaID, acesso.CanalMCP)
		if e != nil {
			return e
		}
		if u.tenantID != p.TenantID {
			return apperr.Unauthorized("Empresa inválida.")
		}
		aplicarEscopo(&p, u, scopes)
		p.LojasDe, p.TodasLojas = p.UserID, authctx.Principal{Perms: u.perms}.Can("*")
		p.Tipo, p.Canal, p.Nome = "oauth", "mcp", u.nome+" ("+app+")"
		p.PoliticaVersao, p.AcessoVersao, p.AcessoModos, p.AcessoRedeRLS = u.politicaVersao, u.acessoVersao, u.acessoModos, u.acessoRede
		p.Campos = u.campos
		p.PerfilIA = u.perfilIA
		p = acesso.Anexar(p)
		// Grava o último uso no máximo uma vez por minuto, para não escrever a cada chamada.
		_, e = tx.Exec(ctx, `UPDATE oauth_concessoes SET last_used_at=now() WHERE id=$1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, id)
		return e
	})
	return p, o.IAM.indisponivelSeInfra(ctx, "iam.verificar_token_oauth", e)
}
func (o *OAuth) RevogarToken(ctx context.Context, token, client string) error {
	return o.IAM.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `UPDATE oauth_concessoes SET revoked_at=now() WHERE client_id::text=$1 AND revoked_at IS NULL AND id IN (SELECT concessao_id FROM oauth_tokens WHERE hash=$2)
			RETURNING id, tenant_id, user_id, loja_id`, client, sha(token))
		if e != nil {
			return e
		}
		revogadas, e := pgx.CollectRows(rows, pgx.RowToStructByPos[concessaoRevogada])
		if e != nil {
			return e
		}
		for _, c := range revogadas {
			if e := audit.LogSys(ctx, tx, atorAplicativo(c.Empresa, c.Usuario, c.Loja), "oauth_conexao", c.ID, "revogada"); e != nil {
				return e
			}
		}
		return nil
	})
}

type concessaoRevogada struct{ ID, Empresa, Usuario, Loja uuid.UUID }

// atorAplicativo é quem age quando o próprio aplicativo conectado revoga o acesso ou apresenta uma credencial já usada (REG-06A):
// a conta é a de quem autorizou.
func atorAplicativo(empresa, usuario, loja uuid.UUID) authctx.Principal {
	return authctx.Principal{TenantID: empresa, UserID: usuario, LojaID: loja, Nome: "Aplicativo conectado", Tipo: "oauth", Canal: "mcp"}
}

type OAuthConexao struct {
	ID      uuid.UUID  `json:"id"`
	Nome    string     `json:"nome"`
	Usuario string     `json:"usuario"`
	Loja    string     `json:"loja"`
	Escopos []string   `json:"escopos"`
	Criada  time.Time  `json:"autorizado_em"`
	Ultimo  *time.Time `json:"ultimo_uso,omitempty"`
}

func (o *OAuth) Conexoes(ctx context.Context, lp httpapi.ListParams) (httpapi.Page[OAuthConexao], error) {
	jan := o.IAM.db.Janela(ctx, lp.Page, lp.PerPage, 0)
	lp.Page, lp.PerPage = jan.Page, jan.Per
	p := authctx.Atual(ctx)
	out := httpapi.Page[OAuthConexao]{Items: []OAuthConexao{}, Page: lp.Page, PerPage: lp.PerPage}
	order := db.Direcao(lp.Order != "asc")
	sort := map[string]string{"nome": "c.app_nome", "autorizado_em": "c.created_at", "ultimo_uso": "c.last_used_at", "loja": "l.nome"}[lp.Sort]
	if sort == "" {
		sort = "c.created_at"
	}
	e := o.IAM.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		where := ` FROM oauth_concessoes c JOIN users u ON u.id=c.user_id JOIN lojas l ON l.id=c.loja_id WHERE c.revoked_at IS NULL AND (c.user_id=$1 OR ($2 AND (NOT $4::boolean OR c.loja_id = ANY($5)))) AND (c.app_nome ILIKE $3 OR u.nome ILIKE $3 OR l.nome ILIKE $3)`
		if e := tx.QueryRow(ctx, `SELECT count(*)`+where, p.UserID, p.Can("config.chaves_api"), db.Contem(lp.Q), restrito, lojas).Scan(&out.Total); e != nil {
			return e
		}
		limite, argsJ := jan.SQLParam(6)
		rows, e := tx.Query(ctx, `SELECT c.id,c.app_nome,u.nome,l.nome,c.escopos,c.created_at,c.last_used_at`+where+` ORDER BY `+sort+` `+order+`,c.id`+limite, append([]any{p.UserID, p.Can("config.chaves_api"), db.Contem(lp.Q), restrito, lojas}, argsJ...)...)
		if e != nil {
			return e
		}
		out.Items, e = pgx.CollectRows(rows, pgx.RowToStructByPos[OAuthConexao])
		return e
	})
	return out, e
}
func (o *OAuth) RevogarConexao(ctx context.Context, id uuid.UUID) error {
	p := authctx.Atual(ctx)
	return o.IAM.db.Tx(ctx, func(tx pgx.Tx) error {
		var uid, lid uuid.UUID
		var revogada bool
		if e := tx.QueryRow(ctx, `SELECT user_id, loja_id, revoked_at IS NOT NULL FROM oauth_concessoes WHERE id=$1 FOR UPDATE`, id).Scan(&uid, &lid, &revogada); e != nil {
			if errors.Is(e, pgx.ErrNoRows) {
				return apperr.NotFound("Conexão")
			}
			return e
		}
		if uid != p.UserID {
			if !p.Can("config.chaves_api") {
				return apperr.NotFound("Conexão")
			}
			if e := perms.RequireLoja(ctx, tx, lid); e != nil {
				return e
			}
		}
		if revogada {
			return apperr.NotFound("Conexão")
		}
		if _, e := tx.Exec(ctx, `UPDATE oauth_concessoes SET revoked_at=now() WHERE id=$1`, id); e != nil {
			return e
		}
		return audit.Log(ctx, tx, "oauth_conexao", id, "revogada", nil)
	})
}
