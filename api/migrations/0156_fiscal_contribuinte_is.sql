-- +goose Up
ALTER TABLE fiscal_lojas ADD COLUMN contribuinte_is boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE fiscal_lojas DROP COLUMN contribuinte_is;
