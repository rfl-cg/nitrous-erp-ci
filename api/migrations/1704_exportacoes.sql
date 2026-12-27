-- +goose Up
ALTER TABLE acesso_config ADD COLUMN exportar_motivo_acima integer CHECK(exportar_motivo_acima>=0),
 ADD COLUMN exportar_aprovar_acima integer CHECK(exportar_aprovar_acima>=0),
 ADD COLUMN exportar_marca boolean NOT NULL DEFAULT false;
ALTER TABLE aprovacoes DROP CONSTRAINT aprovacoes_tipo_check,
 ADD CONSTRAINT aprovacoes_tipo_check CHECK(tipo IN ('compra','pagamento','venda','exportacao'));
-- +goose Down
DELETE FROM aprovacoes WHERE tipo='exportacao';
ALTER TABLE aprovacoes DROP CONSTRAINT aprovacoes_tipo_check,
 ADD CONSTRAINT aprovacoes_tipo_check CHECK(tipo IN ('compra','pagamento','venda'));
ALTER TABLE acesso_config DROP COLUMN exportar_motivo_acima,DROP COLUMN exportar_aprovar_acima,DROP COLUMN exportar_marca;
