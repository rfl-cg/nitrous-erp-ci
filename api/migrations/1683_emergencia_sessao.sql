-- +goose Up
-- Só a família da sessão que comprovou o segundo fator pode receber o acesso.
ALTER TABLE users ADD COLUMN emergencia_familia uuid;
-- +goose Down
ALTER TABLE users DROP COLUMN emergencia_familia;
