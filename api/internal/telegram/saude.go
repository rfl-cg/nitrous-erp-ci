package telegram

import (
	"context"
	"strings"
)

// SaudeBot é a saúde da conexão do bot da plataforma, para a Central do dono.
type SaudeBot struct {
	Configurado bool
	Conectado   bool
	Usuario     string
	WebhookOK   bool
	Pendentes   int
	Detalhe     string
}

// SaudeDaPlataforma pergunta ao Telegram se o bot da plataforma responde (getMe) e se o webhook está no endereço certo e sem erro.
func (s *Service) SaudeDaPlataforma(ctx context.Context) (SaudeBot, error) {
	if s == nil || s.cfg.TokenPlataforma == "" {
		return SaudeBot{Detalhe: "Não configurado: falta o token do bot da plataforma (NITROUS_TELEGRAM_BOT_TOKEN)."}, nil
	}
	out := SaudeBot{Configurado: true}
	if s.cfg.SegredoWebhook == "" {
		out.Detalhe = "Falta o segredo do webhook (NITROUS_TELEGRAM_WEBHOOK_SECRET): o bot não recebe mensagens."
	}
	u, err := s.api.GetMe(ctx, s.cfg.TokenPlataforma)
	if err != nil {
		out.Detalhe = "O Telegram não aceitou o token do bot."
		return out, nil
	}
	out.Conectado, out.Usuario = true, "@"+u.Username
	info, err := s.api.GetWebhookInfo(ctx, s.cfg.TokenPlataforma)
	if err != nil {
		out.Detalhe = "O bot responde, mas não foi possível ler o webhook."
		return out, nil
	}
	esperado := strings.TrimRight(s.cfg.PublicURL, "/") + "/v1/publico/telegram/" + botPlataforma
	out.Pendentes = info.PendingUpdateCount
	out.WebhookOK = info.URL == esperado && info.LastErrorMessage == ""
	switch {
	case info.URL == "":
		out.Detalhe = "O webhook não está registrado: o bot não recebe mensagens."
	case info.URL != esperado:
		out.Detalhe = "O webhook aponta para outro endereço."
	case info.LastErrorMessage != "":
		out.Detalhe = "Falha na entrega pelo Telegram: " + info.LastErrorMessage
	case out.Detalhe == "":
		out.Detalhe = "Bot e webhook em funcionamento."
	}
	return out, nil
}
