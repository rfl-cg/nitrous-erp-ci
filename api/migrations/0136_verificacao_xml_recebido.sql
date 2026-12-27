-- +goose Up
ALTER TABLE notas_compras ADD COLUMN verificacao_xml jsonb;
ALTER TABLE notas_fiscais ADD COLUMN verificacao_xml jsonb;
ALTER TABLE notas_servico ADD COLUMN verificacao_xml jsonb;
ALTER TABLE compras ADD COLUMN verificacao_xml jsonb;

-- +goose Down
ALTER TABLE compras DROP COLUMN verificacao_xml;
ALTER TABLE notas_servico DROP COLUMN verificacao_xml;
ALTER TABLE notas_fiscais DROP COLUMN verificacao_xml;
ALTER TABLE notas_compras DROP COLUMN verificacao_xml;
