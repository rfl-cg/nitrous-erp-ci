-- +goose Up
ALTER TABLE tenant_config
  ADD COLUMN casas_quantidades integer CHECK (casas_quantidades IN (0,2,3,4,5,6,7,8,9,10)),
  ADD COLUMN casas_valores integer CHECK (casas_valores BETWEEN 2 AND 10);

-- +goose Down
ALTER TABLE tenant_config DROP COLUMN casas_quantidades, DROP COLUMN casas_valores;
