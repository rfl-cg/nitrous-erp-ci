-- +goose Up
-- AG-13: a pessoa pode pedir o lembrete da agenda também no WhatsApp do próprio celular confirmado. Desligado por padrão.
ALTER TABLE agenda_preferencias ADD COLUMN lembrete_whatsapp boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE agenda_preferencias DROP COLUMN lembrete_whatsapp;
