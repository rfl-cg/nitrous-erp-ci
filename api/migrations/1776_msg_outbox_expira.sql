-- +goose Up
-- AG-13: aviso com hora marcada. Passado o prazo, a fila não envia mais. Nulo (todas as mensagens de antes): sem prazo.
ALTER TABLE msg_outbox ADD COLUMN expira_em timestamptz;

-- +goose Down
ALTER TABLE msg_outbox DROP COLUMN expira_em;
