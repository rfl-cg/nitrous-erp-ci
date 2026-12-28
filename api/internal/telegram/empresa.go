package telegram

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/rede"
	tokens "nitrous/api/internal/platform/token"
)

// EmpresaTelegram é a configuração do Telegram da empresa (Configurações › Canais de mensagem). O token nunca volta.
type EmpresaTelegram struct {
	Modo                 string     `json:"modo" enum:"plataforma,proprio" doc:"Qual bot atende a empresa: o da plataforma ou um bot próprio (token no cofre)"`
	Ativo                bool       `json:"ativo" doc:"A chave da empresa: desativada, ninguém conecta nem recebe nada pelo Telegram"`
	PlataformaDisponivel bool       `json:"plataforma_disponivel" doc:"Este ambiente tem o bot da plataforma"`
	Bot                  string     `json:"bot" doc:"@usuário do bot da empresa"`
	TemToken             bool       `json:"tem_token"`
	VerificadoEm         *time.Time `json:"verificado_em"`
	Erro                 string     `json:"erro" doc:"Problema identificado na última verificação (vazio: conexão saudável)"`
	VinculosEquipe       int        `json:"vinculos_equipe"`
	VinculosClientes     int        `json:"vinculos_clientes"`
	AvisoClientes        bool       `json:"aviso_clientes" doc:"A chave global do envio automático ao cliente está ativada neste ambiente"`
}

// EmpresaTelegramInput liga/desliga e escolhe o bot.
type EmpresaTelegramInput struct {
	Modo  string `json:"modo" enum:"plataforma,proprio"`
	Ativo bool   `json:"ativo"`
	Token string `json:"token,omitempty" required:"false" writeOnly:"true" maxLength:"200" doc:"Apenas no bot próprio: o token do @BotFather. Somente escrita; vazio mantém o que já existe"`
}

func (s *Service) exigirConfig(ctx context.Context, ler bool) error {
	if ler {
		return perms.Require(ctx, mensageria.Permissao+"|"+mensageria.Permissao+".ver")
	}
	return perms.Require(ctx, mensageria.Permissao)
}

// Empresa lê a configuração.
func (s *Service) Empresa(ctx context.Context) (EmpresaTelegram, error) {
	if err := s.exigirConfig(ctx, true); err != nil {
		return EmpresaTelegram{}, err
	}
	return s.lerEmpresa(ctx)
}

func (s *Service) lerEmpresa(ctx context.Context) (EmpresaTelegram, error) {
	out := EmpresaTelegram{Modo: botPlataforma, PlataformaDisponivel: s.PlataformaConfigurada(), AvisoClientes: s.cfg.AvisoClientes}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var cred bool
		err := tx.QueryRow(ctx, `SELECT ativo, remetente, credenciais_cifradas IS NOT NULL FROM msg_canais WHERE tipo = 'telegram'`).Scan(&out.Ativo, &out.Bot, &cred)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT verificado_em, erro FROM telegram_bots`).Scan(&out.VerificadoEm, &out.Erro)
		switch {
		case err == nil:
			out.Modo, out.TemToken = botProprio, cred
		case err != pgx.ErrNoRows:
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE tipo = 'equipe'), count(*) FILTER (WHERE tipo = 'cliente') FROM telegram_vinculos`).Scan(&out.VinculosEquipe, &out.VinculosClientes)
	})
	return out, err
}

// SalvarEmpresa liga ou desliga o Telegram da empresa e escolhe o bot. No bot próprio valida o token (getMe), registra o webhook com
// um segredo novo e guarda o token cifrado no cofre. Trocar de bot desconecta quem estava no outro (o chat é de um bot só).
func (s *Service) SalvarEmpresa(ctx context.Context, in EmpresaTelegramInput) (EmpresaTelegram, error) {
	if err := s.exigirConfig(ctx, false); err != nil {
		return EmpresaTelegram{}, err
	}
	p := authctx.Atual(ctx)
	antes, _ := s.lerEmpresa(ctx)
	switch in.Modo {
	case botPlataforma:
		if !s.PlataformaConfigurada() {
			return EmpresaTelegram{}, apperr.Conflict("Este ambiente não tem o bot do Telegram da plataforma. Use um bot próprio.")
		}
		u, err := s.botDaPlataforma(ctx)
		if err != nil {
			return EmpresaTelegram{}, err
		}
		var tokenAntigo string
		if antes.Modo == botProprio {
			if conta, _, ok, _ := s.msg.ContaDoCanal(ctx, mensageria.CanalTelegram, true); ok {
				tokenAntigo = strings.TrimSpace(conta.Credenciais["token"])
			}
		}
		if _, err := s.msg.SalvarCanal(ctx, mensageria.CanalTelegram, mensageria.CanalMensagemInput{Provedor: mensageria.ProvedorTelegramBot, Ativo: in.Ativo, Remetente: "@" + u.Username, LimparCredenciais: true}, nil); err != nil {
			return EmpresaTelegram{}, err
		}
		if tokenAntigo != "" {
			_ = s.api.DeleteWebhook(context.WithoutCancel(ctx), tokenAntigo)
		}
		// sempre: a linha do bot próprio (webhook e segredo) sai, senão a empresa ficaria em modo próprio, sem token, e ninguém conectaria
		if err := s.trocarDeBot(ctx, botProprio, "alterado para o bot da plataforma", true); err != nil {
			return EmpresaTelegram{}, err
		}
	case botProprio:
		token := strings.TrimSpace(in.Token)
		if token == "" {
			if conta, _, ok, _ := s.msg.ContaDoCanal(ctx, mensageria.CanalTelegram, true); ok {
				token = strings.TrimSpace(conta.Credenciais["token"])
			}
		}
		if token == "" {
			return EmpresaTelegram{}, apperr.Invalid(map[string]string{"token": "Informe o token do bot (fornecido pelo @BotFather na criação do bot)."})
		}
		u, err := s.api.GetMe(ctx, token)
		if err != nil {
			return EmpresaTelegram{}, apperr.Invalid(map[string]string{"token": "O Telegram não aceitou este token. Verifique se foi copiado por completo."})
		}
		novo := strings.TrimSpace(in.Token) != "" || antes.Modo != botProprio
		var webhookID, segredo string
		if novo {
			if s.cfg.Producao && !rede.EhHTTPS(s.cfg.PublicURL) {
				return EmpresaTelegram{}, apperr.Conflict("O Telegram aceita apenas endereços https. Configure NITROUS_PUBLIC_API_URL com https.")
			}
			webhookID, segredo = tokens.URL(18), tokens.URL(32)
			if err := s.api.SetWebhook(ctx, token, strings.TrimRight(s.cfg.PublicURL, "/")+"/v1/publico/telegram/"+webhookID, segredo); err != nil {
				return EmpresaTelegram{}, apperr.Conflict("Não foi possível registrar o webhook no Telegram. Confira o token e o endereço público da API.")
			}
		}
		if _, err := s.msg.SalvarCanal(ctx, mensageria.CanalTelegram, mensageria.CanalMensagemInput{Provedor: mensageria.ProvedorTelegramBot, Ativo: in.Ativo, Remetente: "@" + u.Username, Credenciais: map[string]string{"token": token}}, nil); err != nil {
			return EmpresaTelegram{}, err
		}
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			if novo {
				if _, err := tx.Exec(ctx, `INSERT INTO telegram_bots (tenant_id, webhook_id, secret_hash, bot_id, username, verificado_em, erro) VALUES (app_tenant(), $1, $2, $3, $4, now(), '')
					ON CONFLICT (tenant_id) DO UPDATE SET webhook_id = EXCLUDED.webhook_id, secret_hash = EXCLUDED.secret_hash, bot_id = EXCLUDED.bot_id, username = EXCLUDED.username, verificado_em = now(), erro = '', atualizado_em = now()`,
					webhookID, tokens.Hash(segredo), u.ID, u.Username); err != nil {
					return err
				}
			}
			return audit.Log(ctx, tx, "telegram", p.TenantID, "bot_proprio", map[string]any{"ativo": in.Ativo, "token_alterado": strings.TrimSpace(in.Token) != ""})
		})
		if err != nil {
			return EmpresaTelegram{}, err
		}
		if novo {
			// bot novo (ou primeira vez): quem estava ligado ao bot anterior não tem mais como falar com a empresa
			if err := s.trocarDeBot(ctx, botPlataforma, "alterado para um bot próprio", false); err != nil {
				return EmpresaTelegram{}, err
			}
			if antes.Modo == botProprio {
				if err := s.trocarDeBot(ctx, botProprio, "alterou o token do bot", false); err != nil {
					return EmpresaTelegram{}, err
				}
			}
		}
	default:
		return EmpresaTelegram{}, apperr.InvalidMsg("Modo inválido.")
	}
	return s.lerEmpresa(ctx)
}

// trocarDeBot apaga os vínculos e os códigos do bot indicado (e, com apagarLinha, a linha do bot próprio) e registra na auditoria.
func (s *Service) trocarDeBot(ctx context.Context, bot, motivo string, apagarLinha bool) error {
	p := authctx.Atual(ctx)
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if apagarLinha {
			// sem o bot próprio a empresa volta ao modo da plataforma: a linha com o webhook e o segredo some junto
			if _, err := tx.Exec(ctx, `DELETE FROM telegram_bots`); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM telegram_codigos WHERE bot = $1`, bot); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM telegram_vinculos WHERE bot = $1`, bot); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "telegram", p.TenantID, "vinculos_removidos", map[string]any{"bot": bot, "motivo": motivo})
	})
}

// Verificar testa a conexão: o bot responde (getMe) e o webhook está registrado e sem erro. Grava o resultado para a tela e para a Central.
func (s *Service) Verificar(ctx context.Context) (EmpresaTelegram, error) {
	if err := s.exigirConfig(ctx, false); err != nil {
		return EmpresaTelegram{}, err
	}
	p := authctx.Atual(ctx)
	e, err := s.lerEmpresa(ctx)
	if err != nil {
		return e, err
	}
	if e.Modo != botProprio {
		// no bot da plataforma a saúde é da plataforma (Central); aqui só confirmamos que o bot responde
		if _, err := s.botDaPlataforma(ctx); err != nil {
			return e, err
		}
		return e, nil
	}
	conta, _, ok, _ := s.msg.ContaDoCanal(ctx, mensageria.CanalTelegram, false)
	token := strings.TrimSpace(conta.Credenciais["token"])
	problema := ""
	switch {
	case !ok || token == "":
		problema = "O canal está desativado ou sem token."
	default:
		if _, err := s.api.GetMe(ctx, token); err != nil {
			problema = "O Telegram não aceitou o token do bot. Gere outro no @BotFather."
		} else if info, err := s.api.GetWebhookInfo(ctx, token); err != nil || info.URL == "" {
			problema = "O webhook do bot não está registrado. Salve a configuração novamente."
		} else if info.LastErrorMessage != "" {
			problema = "Falha na entrega de mensagens pelo Telegram: " + info.LastErrorMessage
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE telegram_bots SET erro = $1, verificado_em = now(), atualizado_em = now()`, problema); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "telegram", p.TenantID, "verificado", map[string]any{"saudavel": problema == ""})
	})
	if err != nil {
		return e, err
	}
	return s.lerEmpresa(ctx)
}
