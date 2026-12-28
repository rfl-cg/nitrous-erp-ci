-- +goose Up
-- PERM-13b: a pessoa pode pedir o aviso de «Aprovação pedida» também no WhatsApp do próprio celular confirmado. Desligado por padrão.
ALTER TABLE notificacao_preferencias ADD COLUMN whatsapp boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE notificacao_preferencias DROP COLUMN whatsapp;
