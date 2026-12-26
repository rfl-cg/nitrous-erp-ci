-- +goose Up
ALTER TABLE ia_gastos ADD COLUMN canal text NOT NULL DEFAULT 'app', ADD COLUMN grupos uuid[] NOT NULL DEFAULT '{}';
CREATE INDEX ia_gastos_pessoa_dia ON ia_gastos(tenant_id,usuario_id,dia);
CREATE INDEX ia_gastos_grupos ON ia_gastos USING gin(grupos);
-- +goose Down
ALTER TABLE ia_gastos DROP COLUMN canal,DROP COLUMN grupos;
