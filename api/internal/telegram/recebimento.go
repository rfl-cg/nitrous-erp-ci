package telegram

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/rede"
	tokens "nitrous/api/internal/platform/token"
)

// Recebimento dos updates do Telegram: autenticação do webhook, tratamento em segundo plano e registro do webhook no Telegram.
// A rota HTTP em si fica em webhook.go.

// Recusas do webhook (os mesmos números do HTTP, sem importar o servidor aqui).
const (
	recusaSegredo     = 401
	recusaInexistente = 404
)

type chaveOrigem struct{}

// origem diz de qual bot veio o update.
type origem struct {
	bot    string
	tenant uuid.UUID // só no bot próprio
}

// Update é o recorte da Update do Telegram que o Nitrous usa.
type Update struct {
	UpdateID      int64             `json:"update_id"`
	Message       *MensagemRecebida `json:"message"`
	CallbackQuery *Callback         `json:"callback_query"`
}

type MensagemRecebida struct {
	MessageID int64    `json:"message_id"`
	From      *Usuario `json:"from"`
	Chat      struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	Text  string `json:"text"`
	Voice *struct {
		FileID   string `json:"file_id"`
		Duration int    `json:"duration"`
		FileSize int64  `json:"file_size"`
	} `json:"voice"`
}

type Callback struct {
	ID      string            `json:"id"`
	From    Usuario           `json:"from"`
	Data    string            `json:"data"`
	Message *MensagemRecebida `json:"message"`
}

// autenticar confere o segredo do webhook. webhookID «plataforma» é o bot da plataforma; outro valor é o endereço de um bot próprio.
func (s *Service) autenticar(ctx context.Context, webhookID, cab string) (origem, int) {
	if webhookID == botPlataforma {
		if !s.PlataformaConfigurada() {
			return origem{}, recusaInexistente
		}
		if cab == "" || !tokens.Igual(cab, s.cfg.SegredoWebhook) {
			return origem{}, recusaSegredo
		}
		return origem{bot: botPlataforma}, 0
	}
	if len(webhookID) < 10 || len(webhookID) > 64 {
		return origem{}, recusaInexistente
	}
	s.mu.Lock()
	if t, ok := s.negativo[webhookID]; ok && s.Agora().Sub(t) < time.Minute {
		s.mu.Unlock()
		return origem{}, recusaInexistente
	}
	s.mu.Unlock()
	var tenant uuid.UUID
	var hash []byte
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, secret_hash FROM app_telegram_bot($1)`, webhookID).Scan(&tenant, &hash)
	})
	if err != nil {
		s.mu.Lock()
		if len(s.negativo) > 10000 {
			clear(s.negativo)
		}
		s.negativo[webhookID] = s.Agora()
		s.mu.Unlock()
		return origem{}, recusaInexistente
	}
	if cab == "" || !tokens.Igual(string(tokens.Hash(cab)), string(hash)) {
		return origem{}, recusaSegredo
	}
	return origem{bot: botProprio, tenant: tenant}, 0
}

// receber trata o update em segundo plano (ou na hora, com Sincrono).
func (s *Service) receber(ctx context.Context, o origem, u Update) {
	ctx = context.WithoutCancel(ctx) // o webhook responde 200 logo: o update não morre com a chamada
	if s.Sincrono {
		s.Tratar(ctx, o, u)
		return
	}
	s.pend.Add(1)
	// o prazo é próprio (3 min); jobs.Go protege contra pânico e leva o observ do contexto
	jobs.Go(ctx, "telegram: tratar update", func() {
		defer s.pend.Done()
		ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		s.Tratar(ctx, o, u)
	})
}

func (s *Service) jaVisto(chave string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	agora := s.Agora()
	if len(s.vistos) > 5000 {
		for k, t := range s.vistos {
			if agora.Sub(t) > 30*time.Minute {
				delete(s.vistos, k)
			}
		}
	}
	if t, ok := s.vistos[chave]; ok && agora.Sub(t) < 30*time.Minute {
		return true
	}
	s.vistos[chave] = agora
	return false
}

func ipMascarado(addr string) string { return rede.MascararIP(ipDe(addr)) }

// ConfigurarWebhookPlataforma registra o webhook do bot da plataforma no Telegram (na subida e de tempos em tempos). Sem token, sem
// segredo ou sem endereço público não faz nada.
func (s *Service) ConfigurarWebhookPlataforma(ctx context.Context) error {
	if !s.PlataformaConfigurada() || s.cfg.PublicURL == "" {
		return nil
	}
	if s.cfg.Producao && !rede.EhHTTPS(s.cfg.PublicURL) {
		slog.ErrorContext(ctx, "telegram: o webhook exige https; defina NITROUS_PUBLIC_API_URL com https")
		return nil
	}
	return s.api.SetWebhook(ctx, s.cfg.TokenPlataforma, strings.TrimRight(s.cfg.PublicURL, "/")+"/v1/publico/telegram/"+botPlataforma, s.cfg.SegredoWebhook)
}

// registraWebhook diz se este servidor tem o que registrar: sem bot, endereço público ou https em produção, não há rotina.
func (s *Service) registraWebhook() bool {
	return s.PlataformaConfigurada() && s.cfg.PublicURL != "" && (!s.cfg.Producao || rede.EhHTTPS(s.cfg.PublicURL))
}

// Iniciar registra o webhook da plataforma e o confere a cada hora (o Telegram o apaga se o endereço falhar por muito tempo).
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	pronto := make(chan struct{})
	jobs.Go(ctx, "telegram: webhook da plataforma", func() {
		defer close(pronto)
		rotina := jobs.Rotina{Rotulo: "telegram: webhook da plataforma", Intervalo: time.Hour, ErroJaRegistrado: true}
		cobrada := s.registraWebhook()
		if cobrada {
			jobs.Anunciar(ctx, rotina)
		}
		for ctx.Err() == nil {
			rodada := func(ctx context.Context) error {
				err := s.ConfigurarWebhookPlataforma(ctx)
				if err != nil && ctx.Err() == nil {
					slog.WarnContext(ctx, "telegram: não consegui registrar o webhook da plataforma", "erro", Mascarar(err.Error()))
				}
				return err
			}
			if cobrada {
				_ = jobs.Acompanhada(ctx, rotina, rodada) // o erro sai no registro acima
			} else {
				_ = rodada(ctx) // sem rotina cobrada: mantém o aviso de https em produção
			}
			_ = espera.Dormir(ctx, time.Hour)
		}
	})
	return pronto
}
