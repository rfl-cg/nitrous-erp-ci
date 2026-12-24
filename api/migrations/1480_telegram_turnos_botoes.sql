-- CON-11: o Assistente e a conversa que vende passam a atender também pelo Telegram.
-- whatsapp_turnos ganha o canal (cada canal confirma só as propostas que mostrou); o prefixo «tg:» no mensagem_id evita colisão.
-- msg_outbox.botoes: botões embutidos da mensagem (aprovar/rejeitar), com dados assinados na hora de enfileirar.

-- +goose Up
ALTER TABLE whatsapp_turnos ADD COLUMN canal text NOT NULL DEFAULT 'whatsapp' CHECK (canal IN ('whatsapp', 'telegram'));
ALTER TABLE msg_outbox ADD COLUMN botoes jsonb;

-- +goose Down
ALTER TABLE msg_outbox DROP COLUMN botoes;
ALTER TABLE whatsapp_turnos DROP COLUMN canal;
