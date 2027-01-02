-- +goose Up
ALTER TABLE nota_itens ADD COLUMN dfe_referenciado jsonb;

-- +goose Down
ALTER TABLE nota_itens DROP COLUMN dfe_referenciado;
