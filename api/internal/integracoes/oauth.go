package integracoes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"nitrous/api/internal/platform/token"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
)

// OAuth genérico da Central (MP-01): o conector que autoriza no site do provedor implementa ConectorOAuth. O «state» que vai ao
// provedor é um envelope cifrado e de uso único (registro em integracoes_oauth_estados); o nonce do cookie prova que o retorno
// é do MESMO navegador que iniciou (mesma defesa dos Canais de venda). Os tokens ficam em integracoes_credenciais, cifrados.

// ConectorOAuth é o conector que conecta pela autorização no site do provedor.
type ConectorOAuth interface {
	Conector
	// OAuthDisponivel diz se o aplicativo do Nitrous está configurado no provedor (client id e secret do ambiente).
	OAuthDisponivel() bool
	// RotaRetorno é o último trecho de /v1/integracoes/retorno/{rota}, cadastrado no provedor como URL de retorno.
	RotaRetorno() string
	URLAutorizacao(state, redirect, ambiente string) string
	// TrocarCodigo troca o código por tokens (campos access_token e refresh_token) e diz quando o acesso vence.
	TrocarCodigo(ctx context.Context, code, redirect, ambiente string) (Credenciais, time.Time, error)
	// Renovar usa o refresh_token; devolve ErrReautorizar quando o provedor o recusou (a pessoa precisa conectar de novo).
	Renovar(ctx context.Context, cred Credenciais, ambiente string) (Credenciais, time.Time, error)
}

// ErrReautorizar: o provedor recusou a renovação; a conexão passa a «reconectar».
var ErrReautorizar = errors.New("a autorização venceu ou foi revogada")

// ErrReconectar é devolvido a quem precisa de um token e a conexão não o tem mais.
var ErrReconectar = errors.New("a conexão precisa ser refeita")

// NomeCookieNonce é o cookie (HttpOnly, SameSite=Lax) que amarra o retorno ao navegador que iniciou a conexão.
const NomeCookieNonce = "nitrous_integ_nonce"

type configOAuth struct{ publica, app string }

// ConfigurarOAuth define a base pública da API (URL de retorno e dos avisos) e a do app (para onde o navegador volta).
func (s *Service) ConfigurarOAuth(urlPublica, urlApp string) {
	s.mu.Lock()
	s.oauth = configOAuth{publica: strings.TrimRight(urlPublica, "/"), app: strings.TrimRight(urlApp, "/")}
	s.mu.Unlock()
}

func (s *Service) configOAuth() configOAuth {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.oauth
}

// URLApp é a base do app web (para links nas mensagens e no redirecionamento).
func (s *Service) URLApp() string { return s.configOAuth().app }

// URLPublica é a base pública da API.
func (s *Service) URLPublica() string { return s.configOAuth().publica }

func (s *Service) oauthDe(id string) ConectorOAuth {
	if oc, ok := s.conector(id).(ConectorOAuth); ok && oc.OAuthDisponivel() {
		return oc
	}
	return nil
}

func (s *Service) oauthPorRota(rota string) (string, ConectorOAuth) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for id, c := range s.conectores {
		if oc, ok := c.(ConectorOAuth); ok && oc.RotaRetorno() == rota && oc.OAuthDisponivel() {
			return id, oc
		}
	}
	return "", nil
}

type estadoOAuth struct {
	Tenant uuid.UUID `json:"t"`
	ID     uuid.UUID `json:"i"`
	Expira int64     `json:"e"`
}

var errEstadoOAuth = errors.New("estado de autorização inválido ou vencido")

func (v *Cofre) selarEstado(e estadoOAuth) (string, error) {
	if v == nil || v.c == nil {
		return "", errors.New("chave de criptografia do servidor não configurada")
	}
	b, _ := json.Marshal(e)
	c, err := v.c.Cifrar(b, "integracoes|estado")
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(c), nil
}

func (v *Cofre) abrirEstado(s string, agora time.Time) (estadoOAuth, error) {
	if v == nil || v.c == nil || len(s) > 600 {
		return estadoOAuth{}, errEstadoOAuth
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return estadoOAuth{}, errEstadoOAuth
	}
	b, err := v.c.Decifrar(raw, "integracoes|estado")
	if err != nil {
		return estadoOAuth{}, errEstadoOAuth
	}
	var e estadoOAuth
	if json.Unmarshal(b, &e) != nil || e.Tenant == uuid.Nil || e.ID == uuid.Nil || agora.Unix() > e.Expira {
		return estadoOAuth{}, errEstadoOAuth
	}
	return e, nil
}

func hashNonce(n string) []byte { return token.Hash(n) }

// verificadorPKCE deriva o code_verifier do nonce do cookie: só o navegador que iniciou a conexão o tem, e o banco (que guarda o hash
// do nonce) não basta para recalculá-lo. Nada a mais para guardar.
func verificadorPKCE(nonce string) string {
	return base64.RawURLEncoding.EncodeToString(token.Hash("pkce|" + nonce))
}

// urlAutorizacao monta o endereço de autorização, com o desafio PKCE (S256) quando o conector o aceita.
func urlAutorizacao(oc ConectorOAuth, state, redirect, ambiente, nonce string) string {
	if pk, ok := oc.(ConectorPKCE); ok {
		return pk.URLAutorizacaoPKCE(state, redirect, ambiente, base64.RawURLEncoding.EncodeToString(token.Hash(verificadorPKCE(nonce))))
	}
	return oc.URLAutorizacao(state, redirect, ambiente)
}

func trocarCodigo(ctx context.Context, oc ConectorOAuth, code, redirect, ambiente, nonce string) (Credenciais, time.Time, error) {
	if pk, ok := oc.(ConectorPKCE); ok {
		return pk.TrocarCodigoPKCE(ctx, code, redirect, ambiente, verificadorPKCE(nonce))
	}
	return oc.TrocarCodigo(ctx, code, redirect, ambiente)
}

// AssinarAviso é o segredo do endereço que o provedor chama para avisar: «rotação.HMAC» da empresa, da conexão e da rotação. Não
// fica guardado; girar a rotação invalida o endereço antigo. Vazio sem a chave mestra.
func (v *Cofre) AssinarAviso(provedor, tenant, conexao string, rotacao int) string {
	if v == nil || v.c == nil {
		return ""
	}
	return strconv.Itoa(rotacao) + "." + base64.RawURLEncoding.EncodeToString(v.c.Assinar(textoAviso(provedor, tenant, conexao, rotacao)))
}

func textoAviso(provedor, tenant, conexao string, rotacao int) string {
	return "aviso|" + provedor + "|" + tenant + "|" + conexao + "|" + strconv.Itoa(rotacao)
}

// ConferirAviso diz se o MAC vale para o texto com alguma chave do anel (e a assinatura antiga, na janela de compatibilidade).
func (v *Cofre) ConferirAviso(texto string, mac []byte) bool {
	return v != nil && v.c != nil && v.c.ConferirAssinatura(texto, mac)
}

// ConferirAviso confere o token do endereço em tempo constante, na memória, antes de qualquer acesso ao banco. Devolve a rotação.
func (s *Service) ConferirAviso(provedor string, tenant, conexao uuid.UUID, token string) (int, bool) {
	i := strings.IndexByte(token, '.')
	if i <= 0 || i > 6 || s.cofre == nil {
		return 0, false
	}
	rot := 0
	for _, c := range token[:i] {
		if c < '0' || c > '9' {
			return 0, false
		}
		rot = rot*10 + int(c-'0')
	}
	// Vale a assinatura de qualquer chave do anel (o endereço registrado antes da rotação continua valendo) e, na janela de
	// compatibilidade (NITROUS_ASSINATURA_LEGADA), a assinatura antiga, feita direto com a chave.
	mac, err := base64.RawURLEncoding.DecodeString(token[i+1:])
	if err != nil {
		return 0, false
	}
	return rot, s.cofre.ConferirAviso(textoAviso(provedor, tenant.String(), conexao.String(), rot), mac)
}

func (s *Service) iniciarOAuth(ctx context.Context, id string, oc ConectorOAuth, ambiente, apelido string) (IntegIniciarOut, error) {
	if s.cofre == nil {
		return IntegIniciarOut{}, apperr.Conflict("A chave de criptografia do servidor não está configurada: não é possível armazenar credenciais.")
	}
	cfg := s.configOAuth()
	if cfg.publica == "" {
		return IntegIniciarOut{}, apperr.Conflict("A API não tem um endereço público configurado (NITROUS_PUBLIC_API_URL): o provedor não teria endereço de retorno.")
	}
	p := authctx.Atual(ctx)
	if m, ok := metadadoDe(id); ok && m.Pessoal && (p.Tipo != "usuario" || p.UserID == uuid.Nil) {
		return IntegIniciarOut{}, apperr.Forbidden("Somente um usuário conectado ao sistema pode conectar a própria conta.") // a conexão pessoal nasce ligada a quem a fez
	}
	nonce := token.URL(32)
	estadoID := uuid.Must(uuid.NewV7())
	exp := s.agora().Add(10 * time.Minute)
	var user any
	if u := p.AtorID(); u != uuid.Nil {
		user = u
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO integracoes_oauth_estados (id, provedor, ambiente, apelido, user_id, nonce_hash, expira_em) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			estadoID, id, ambiente, apelido, user, hashNonce(nonce), exp)
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, ConexaoAuditoria, estadoID, "conexao_pedida", map[string]any{"provedor": id, "ambiente": ambiente})
	}); err != nil {
		return IntegIniciarOut{}, err
	}
	envelope, err := s.cofre.selarEstado(estadoOAuth{Tenant: p.TenantID, ID: estadoID, Expira: exp.Unix()})
	if err != nil {
		return IntegIniciarOut{}, err
	}
	return IntegIniciarOut{Tipo: "oauth", URL: urlAutorizacao(oc, envelope, cfg.publica+"/v1/integracoes/retorno/"+oc.RotaRetorno(), ambiente, nonce), Nonce: nonce}, nil
}

// Retorno é o retorno público do OAuth. O envelope cifrado e de uso único prova que a conexão foi iniciada por nós; o nonce do
// cookie, que é o mesmo navegador. Devolve se deu certo e a mensagem para a pessoa (em português, sem segredo).
func (s *Service) Retorno(ctx context.Context, rota, code, state, nonce, erroProvedor string) (provedor string, ok bool, msg string) {
	id, oc := s.oauthPorRota(rota)
	if oc == nil {
		return "", false, "Esta integração não está disponível."
	}
	falha := func(m string) (string, bool, string) { return id, false, m }
	env, err := s.cofre.abrirEstado(state, s.agora())
	if err != nil {
		return falha("O link de autorização venceu ou já foi usado. Comece a conexão novamente.")
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: env.Tenant, Nome: "Central de integrações", Tipo: "sistema", Canal: "retorno"})
	var e struct {
		provedor, ambiente, apelido string
		user                        *uuid.UUID
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `DELETE FROM integracoes_oauth_estados WHERE id = $1 AND expira_em > now() AND nonce_hash = $2 RETURNING provedor, ambiente, apelido, user_id`,
			env.ID, hashNonce(nonce)).Scan(&e.provedor, &e.ambiente, &e.apelido, &e.user)
	})
	if err != nil || e.provedor != id {
		return falha("O link de autorização venceu ou já foi usado. Comece a conexão novamente.")
	}
	if erroProvedor != "" || code == "" {
		return falha("A autorização foi negada. Tente conectar novamente.")
	}
	cx, cancela := context.WithTimeout(ctx, 20*time.Second)
	defer cancela()
	cred, expira, err := trocarCodigo(cx, oc, code, s.configOAuth().publica+"/v1/integracoes/retorno/"+oc.RotaRetorno(), e.ambiente, nonce)
	if err != nil {
		slog.WarnContext(ctx, "integracoes: troca do código falhou", "provedor", id, "err", err)
		return falha("Não foi possível concluir a autorização no serviço. Tente novamente em instantes.")
	}
	t, err := oc.Testar(cx, cred, e.ambiente)
	if err != nil {
		return falha("O serviço não aceitou a autorização: " + err.Error())
	}
	apelido := strings.TrimSpace(e.apelido)
	if apelido == "" {
		apelido = t.Apelido
	}
	if apelido == "" {
		if m, ok := metadadoDe(id); ok {
			apelido = m.Nome
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var conexao uuid.UUID
		novo := false
		err := tx.QueryRow(ctx, `SELECT id FROM integracoes_conexoes WHERE provedor = $1 AND ext_conta_id = $2 AND estado <> 'desconectada' FOR UPDATE`, id, t.ExtContaID).Scan(&conexao)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			novo = true
			conexao = uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(ctx, `INSERT INTO integracoes_conexoes (id, provedor, apelido, ext_conta_id, ambiente, estado, escopos, created_by) VALUES ($1, $2, $3, $4, $5, 'conectada', $6, $7)`,
				conexao, id, apelido, t.ExtContaID, e.ambiente, nzs(t.Escopos), e.user); err != nil {
				return err
			}
		case err != nil:
			return err
		default: // a mesma conta autorizando de novo: renova as credenciais da conexão que já existe
			if _, err := tx.Exec(ctx, `UPDATE integracoes_conexoes SET estado = 'conectada', erro_codigo = '', erro_msg = '', ambiente = $2, escopos = $3, updated_at = now(), saude_em = clock_timestamp() WHERE id = $1`,
				conexao, e.ambiente, nzs(t.Escopos)); err != nil {
				return err
			}
		}
		if err := s.guardar(ctx, tx, env.Tenant, conexao, cred); err != nil {
			return err
		}
		if !expira.IsZero() {
			if _, err := tx.Exec(ctx, `UPDATE integracoes_credenciais SET expira_em = $2 WHERE conexao_id = $1 AND campo = 'access_token'`, conexao, expira); err != nil {
				return err
			}
		}
		s.mu.RLock()
		gancho := s.aoConectar[id]
		s.mu.RUnlock()
		if gancho != nil {
			if err := gancho(ctx, tx, conexao, e.user); err != nil {
				return err
			}
		}
		resumo := "Conexão feita pela autorização no site (" + rotuloAmbiente(e.ambiente) + ")"
		if !novo {
			resumo = "Conta autorizada novamente; credenciais renovadas"
		}
		if err := s.evento(ctx, tx, &conexao, id, "conectada", "ok", resumo); err != nil {
			return err
		}
		return audit.Log(ctx, tx, ConexaoAuditoria, conexao, "conectar_oauth", map[string]any{"provedor": id, "ambiente": e.ambiente})
	})
	if err != nil {
		if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindConflict && ae.Msg != "" { // recusa do módulo dono do provedor (aoConectar): a pessoa lê o motivo
			return falha(ae.Msg)
		}
		slog.ErrorContext(ctx, "integracoes: gravar conexão do retorno", "provedor", id, "err", err)
		return falha("Não foi possível salvar a conexão. Tente novamente.")
	}
	return id, true, "Conta conectada."
}
