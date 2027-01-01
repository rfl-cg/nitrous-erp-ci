-- +goose Up
ALTER TABLE fiscal_lojas ADD COLUMN valor_liquido boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE fiscal_lojas DROP COLUMN valor_liquido;
