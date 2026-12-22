-- CRM-G11: teto do ajuste manual do gestor (por lançamento), configurável. Padrão R$ 10.000,00.
-- +goose Up
ALTER TABLE flex_config ADD COLUMN ajuste_max numeric(14,2) NOT NULL DEFAULT 10000 CHECK (ajuste_max > 0);

-- +goose Down
ALTER TABLE flex_config DROP COLUMN ajuste_max;
