package telegram

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/atendente"
	"nitrous/api/internal/conversa"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mensageria"
)

// Config do Telegram (vem do ambiente).
type Config struct {
	TokenPlataforma string // NITROUS_TELEGRAM_BOT_TOKEN: o bot da plataforma; vazio = só bot próprio das empresas
	SegredoWebhook  string // NITROUS_TELEGRAM_WEBHOOK_SECRET: enviado pelo Telegram em X-Telegram-Bot-Api-Secret-Token ao webhook do bot da plataforma
	PublicURL       string // endereço público da API (o Telegram chama PublicURL/v1/publico/telegram/{id})
	AppURL          string // endereço público do app: o único link que as respostas podem ter
	SegredoApp      string // de onde sai a chave que assina os botões
	Producao        bool
	// AvisoClientes é a chave global do envio automático ao cliente (NITROUS_MENSAGERIA_SITUACAO): desligada, nenhum aviso sai para cliente.
	AvisoClientes  bool
	ValidadeCodigo time.Duration // vida do link de conexão (padrão 15 min)
	// ExigeSegundoFator é o gancho do futuro «2FA acima de um valor» das Permissões v2: devolve true quando a aprovação não pode sair
	// pelo Telegram e a pessoa precisa decidir no app. Hoje ninguém o define (nil = nunca exige).
	ExigeSegundoFator func(ctx context.Context, tipo string, alvo uuid.UUID) bool
}

// Service é o Telegram do Nitrous. HTTP, MCP e o webhook chamam estes mesmos métodos.
type Service struct {
	db    *db.DB
	cfg   Config
	api   *Cliente
	msg   *mensageria.Service
	iam   *iam.Service
	atend *atendente.Service
	conv  *conversa.Service
	aprov *aprovacao.Service
	apmcp *aprovacaomcp.Service
	assin Assinador

	// Sincrono faz o webhook tratar o update antes de responder (testes). Em produção responde 200 e trata em segundo plano.
	Sincrono bool
	Agora    func() time.Time

	limChat    *limite.Limitador
	limEmpresa *limite.Limitador
	limFalha   *limite.Limitador // tentativas recusadas no webhook (401/404), por IP

	mu       sync.Mutex
	vistos   map[string]time.Time
	negativo map[string]time.Time // endereços de webhook que não existem (cache negativo por 1 min: não vai ao banco de novo)
	botP     Usuario              // o bot da plataforma (getMe), guardado por 10 min
	botPEm   time.Time
	pend     sync.WaitGroup
}

// New monta o serviço. conv e atend podem ser nil em testes que só usam a vinculação.
func New(d *db.DB, cfg Config, api *Cliente, msg *mensageria.Service, i *iam.Service, at *atendente.Service, cv *conversa.Service, ap *aprovacao.Service, apm *aprovacaomcp.Service) *Service {
	if cfg.ValidadeCodigo <= 0 {
		cfg.ValidadeCodigo = 15 * time.Minute
	}
	if api == nil {
		api = NovoCliente("")
	}
	lc := limite.NovoLimitador(15, time.Minute)
	lc.Teto = 5000
	return &Service{db: d, cfg: cfg, api: api, msg: msg, iam: i, atend: at, conv: cv, aprov: ap, apmcp: apm, assin: NovoAssinador(cfg.SegredoApp),
		Agora: time.Now, limChat: lc, limEmpresa: limite.NovoLimitador(600, time.Hour), limFalha: limite.NovoLimitador(20, time.Minute), vistos: map[string]time.Time{}, negativo: map[string]time.Time{}}
}

// Cliente devolve o cliente da Bot API (testes).
func (s *Service) Cliente() *Cliente { return s.api }

// Aguardar espera o fim dos updates em andamento (testes e desligamento).
func (s *Service) Aguardar() { s.pend.Wait() }

// Adaptador devolve o provedor da mensageria, para registrar na montagem.
func (s *Service) Adaptador() *Adaptador {
	return &Adaptador{C: s.api, TokenPlataforma: s.cfg.TokenPlataforma}
}

// PlataformaConfigurada diz se há bot da plataforma (token e segredo do webhook).
func (s *Service) PlataformaConfigurada() bool {
	return s != nil && s.cfg.TokenPlataforma != "" && s.cfg.SegredoWebhook != ""
}

// ---------- utilidades ----------

const (
	botPlataforma = "plataforma"
	botProprio    = "proprio"
)

func ctxEmpresa(ctx context.Context, tenant uuid.UUID) context.Context {
	return authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Telegram", Tipo: "sistema", Canal: "telegram"})
}

func mascarar(chat int64) string {
	s := strconv.FormatInt(chat, 10)
	if len(s) <= 4 {
		return "••••"
	}
	return "••••" + s[len(s)-3:]
}

// pessoaLogada confere que quem chama é uma pessoa (sessão), nunca chave de API nem agente.
func pessoaLogada(ctx context.Context) (authctx.Principal, error) {
	p, ok := authctx.From(ctx)
	if !ok || p.Tipo != "usuario" || p.UserID == uuid.Nil || p.TenantID == uuid.Nil {
		return p, apperr.Forbidden("A conexão do Telegram é exclusiva da sessão de um usuário, não de chave de API nem de agente.")
	}
	return p, nil
}

// vinculo é um chat ligado a alguém, como a função app_telegram_vinculos devolve.
type vinculo struct {
	Tenant, ID uuid.UUID
	Tipo       string
	User       *uuid.UUID
	Pessoa     *uuid.UUID
}

// vinculosDoChat acha os vínculos do chat no bot. tenant nulo = todas as empresas (bot da plataforma). Roda como nitrous_sys, só pelas funções.
func (s *Service) vinculosDoChat(ctx context.Context, bot string, chat int64, tenant *uuid.UUID) ([]vinculo, error) {
	var out []vinculo
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT tenant_id, id, tipo, user_id, pessoa_id FROM app_telegram_vinculos($1, $2, $3)`, chat, bot, tenant)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (vinculo, error) {
			var v vinculo
			return v, r.Scan(&v.Tenant, &v.ID, &v.Tipo, &v.User, &v.Pessoa)
		})
		return err
	})
	return out, err
}

// tokenDoBot devolve o token com que se responde neste bot: o da plataforma ou o do cofre da empresa. ok=false: não dá para responder.
func (s *Service) tokenDoBot(ctx context.Context, bot string, tenant uuid.UUID) (string, bool) {
	if bot == botPlataforma {
		return s.cfg.TokenPlataforma, s.cfg.TokenPlataforma != ""
	}
	conta, _, ok, err := s.msg.ContaDoCanal(ctxEmpresa(ctx, tenant), mensageria.CanalTelegram, false)
	if err != nil || !ok {
		return "", false
	}
	t := strings.TrimSpace(conta.Credenciais["token"])
	return t, t != ""
}

// canalLigado diz se a empresa ligou o Telegram (a chave por empresa) e devolve o remetente (@bot).
func (s *Service) canalLigado(ctx context.Context, tenant uuid.UUID) (string, bool) {
	conta, _, ok, err := s.msg.ContaDoCanal(ctxEmpresa(ctx, tenant), mensageria.CanalTelegram, false)
	if err != nil || !ok {
		return "", false
	}
	return conta.Remetente, true
}

// dizer envia uma resposta de conversa direto ao chat (sem a fila): a resposta tem de chegar logo. Erro só vai para o log.
func (s *Service) dizer(ctx context.Context, token string, chat int64, texto string, botoes [][]BotaoInline) {
	if token == "" || strings.TrimSpace(texto) == "" {
		return
	}
	if _, err := s.api.Enviar(ctx, token, strconv.FormatInt(chat, 10), texto, botoes); err != nil {
		slog.WarnContext(ctx, "telegram: a resposta não foi enviada", "chat", mascarar(chat), "erro", Mascarar(err.Error()))
	}
}

// botDaPlataforma devolve o usuário do bot da plataforma (getMe), guardado por 10 minutos.
func (s *Service) botDaPlataforma(ctx context.Context) (Usuario, error) {
	s.mu.Lock()
	if s.botP.Username != "" && s.Agora().Sub(s.botPEm) < 10*time.Minute {
		u := s.botP
		s.mu.Unlock()
		return u, nil
	}
	s.mu.Unlock()
	if s.cfg.TokenPlataforma == "" {
		return Usuario{}, apperr.Conflict("O bot do Telegram da plataforma não está configurado.")
	}
	u, err := s.api.GetMe(ctx, s.cfg.TokenPlataforma)
	if err != nil {
		return Usuario{}, apperr.Conflict("O Telegram não respondeu agora. Tente novamente em instantes.")
	}
	s.mu.Lock()
	s.botP, s.botPEm = u, s.Agora()
	s.mu.Unlock()
	return u, nil
}
