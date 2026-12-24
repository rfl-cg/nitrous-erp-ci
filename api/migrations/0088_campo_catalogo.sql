-- +goose Up
-- VC-01: catálogo de campo (vendedor no celular e no tablet).
-- 1) Visibilidade de estoque: o vendedor só vê produto com saldo na loja ou de grupo marcado «aparece sem estoque no campo»;
--    quem tem a visão completa (itens.produtos.editar) vê tudo. O interruptor geral liga e desliga a regra na empresa.
-- 2) Delta do cache offline: preço e saldo ganham `updated_at` (o item já tinha) para o app baixar só o que mudou.
ALTER TABLE grupos_produtos ADD COLUMN campo_sem_estoque boolean NOT NULL DEFAULT false;

CREATE TABLE campo_config (
  tenant_id       uuid PRIMARY KEY REFERENCES tenants(id),
  filtrar_estoque boolean NOT NULL DEFAULT true,
  updated_at      timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE campo_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE campo_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON campo_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON campo_config TO nitrous_app;

ALTER TABLE item_precos ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE item_lojas ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
-- +goose StatementBegin
CREATE FUNCTION app_toca_updated_at() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER item_precos_updated_at BEFORE INSERT OR UPDATE ON item_precos FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
CREATE TRIGGER item_lojas_updated_at BEFORE INSERT OR UPDATE ON item_lojas FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
-- Todo UPDATE do item (inclusive exclusão lógica e edição em massa) e do grupo marca a mudança, para o delta enxergar.
CREATE TRIGGER itens_updated_at BEFORE UPDATE ON itens FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
CREATE TRIGGER grupos_produtos_updated_at BEFORE UPDATE ON grupos_produtos FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
CREATE INDEX itens_updated_idx ON itens (tenant_id, updated_at) WHERE pai_id IS NULL;

-- +goose Down
DROP INDEX itens_updated_idx;
DROP TRIGGER grupos_produtos_updated_at ON grupos_produtos;
DROP TRIGGER itens_updated_at ON itens;
DROP TRIGGER item_lojas_updated_at ON item_lojas;
DROP TRIGGER item_precos_updated_at ON item_precos;
DROP FUNCTION app_toca_updated_at();
ALTER TABLE item_lojas DROP COLUMN updated_at;
ALTER TABLE item_precos DROP COLUMN updated_at;
DROP TABLE campo_config;
ALTER TABLE grupos_produtos DROP COLUMN campo_sem_estoque;
