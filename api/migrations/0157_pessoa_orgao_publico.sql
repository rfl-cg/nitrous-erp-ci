-- +goose Up
ALTER TABLE pessoas ADD COLUMN orgao_publico boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE pessoas DROP COLUMN orgao_publico;
