package telegram

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/mensageria"
	pt "nitrous/api/internal/platform/texto"
)

// consentir trata o toque em «Aceito» ou «Não aceito» do cliente. Só aqui o cliente é vinculado e o consentimento é gravado (origem
// resposta_do_contato): sem o toque, o convite não vale nada. O id do botão é o do código do convite, ainda não usado.
func (s *Service) consentir(ctx context.Context, o origem, token string, chat int64, cb *Callback, codigoID uuid.UUID, op byte) {
	s.tirarBotoes(ctx, token, chat, cb)
	c, ok := s.buscarCodigo(ctx, `SELECT id, tenant_id, tipo, user_id, pessoa_id, bot FROM app_telegram_codigo_id($1)`, codigoID)
	if !ok || c.Tipo != "cliente" || c.Bot != o.bot || (o.bot == botProprio && c.Tenant != o.tenant) || c.Pessoa == nil {
		s.dizer(ctx, token, chat, msgLinkInvalido, nil)
		return
	}
	if op != OpAprovar {
		s.dizer(ctx, token, chat, "Confirmado: nenhum aviso será enviado por este canal.", nil)
		return
	}
	if _, ligado := s.canalLigado(ctx, c.Tenant); !ligado {
		s.dizer(ctx, token, chat, msgDesligado, nil)
		return
	}
	v, err := s.vincular(ctx, c.ID, chat, "")
	if err != nil {
		s.dizer(ctx, token, chat, msgLinkInvalido, nil)
		return
	}
	ectx := ctxEmpresa(ctx, c.Tenant)
	if err := s.msg.ConsentimentoDoContato(ectx, mensageria.CanalTelegram, chatEmTexto(chat), mensageria.ConsentimentoConcedido, c.Pessoa, "Aceito no bot do Telegram"); err != nil {
		slog.ErrorContext(ctx, "telegram: não consegui registrar o consentimento", "chat", mascarar(chat), "erro", err.Error())
		s.dizer(ctx, token, chat, "Não foi possível registrar o seu aceite no momento. Toque no link novamente mais tarde.", nil)
		return
	}
	_ = s.db.TxRegistrando(ectx, "telegram.auditoria.conectado_cliente", func(tx pgx.Tx) error {
		return audit.Log(ectx, tx, "telegram", v, "conectado", map[string]any{"tipo": "cliente", "bot": o.bot, "chat": mascarar(chat)})
	})
	s.dizer(ctx, token, chat, "Confirmado: você receberá os avisos de "+pt.UmaLinha(s.nomeDaEmpresa(ctx, c.Tenant))+" por este canal. Envie /sair para deixar de recebê-los.", nil)
}

// AvisarCliente enfileira um aviso (boleto, orçamento, entrega) para o cliente que conectou o Telegram. Só sai com o consentimento
// vigente e com a chave global do envio ao cliente ligada; a mensageria bloqueia sem consentimento. ok=false: o cliente não usa Telegram.
func (s *Service) AvisarCliente(ctx context.Context, pessoa uuid.UUID, chave, texto string) (bool, error) {
	if !s.cfg.AvisoClientes {
		return false, nil
	}
	var chat int64
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT chat_id FROM telegram_vinculos WHERE tipo = 'cliente' AND pessoa_id = $1 ORDER BY vinculado_em DESC LIMIT 1`, pessoa).Scan(&chat)
	})
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = s.msg.Enfileirar(ctx, mensageria.Entrada{Canal: mensageria.CanalTelegram, Finalidade: mensageria.FinalidadeCliente, Destino: chatEmTexto(chat), Texto: texto,
		Chave: "tg-cliente:" + chave, Origem: "telegram_cliente", OrigemID: &pessoa})
	if err == mensageria.ErroCanalInativo {
		return false, nil
	}
	return err == nil, err
}
