-- +goose Up
CREATE TABLE tenant_config (
 tenant_id uuid PRIMARY KEY REFERENCES tenants(id),
 registros_por_pagina integer NOT NULL DEFAULT 20 CHECK (registros_por_pagina BETWEEN 20 AND 100 AND registros_por_pagina % 10 = 0),
 bloquear_documento_repetido boolean NOT NULL DEFAULT true
);
ALTER TABLE tenant_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON tenant_config TO nitrous_app;
INSERT INTO tenant_config(tenant_id) SELECT id FROM tenants;
ALTER TABLE itens ADD COLUMN estoque_proprio_kit boolean NOT NULL DEFAULT false;
ALTER TABLE pessoas ADD COLUMN documento_exclusivo boolean NOT NULL DEFAULT true;
DROP INDEX pessoas_documento_uq;
CREATE UNIQUE INDEX pessoas_documento_uq ON pessoas(tenant_id, papel, documento) WHERE documento IS NOT NULL AND deleted_at IS NULL AND documento_exclusivo;
-- A linha de configuração, lida com FOR SHARE, serializa a mudança da opção com os cadastros concorrentes sem travar um cadastro contra o outro.
-- +goose StatementBegin
CREATE FUNCTION app_documento_exclusivo() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO tenant_config(tenant_id) VALUES (NEW.tenant_id) ON CONFLICT DO NOTHING;
 SELECT bloquear_documento_repetido INTO NEW.documento_exclusivo FROM tenant_config WHERE tenant_id = NEW.tenant_id FOR SHARE;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER pessoas_documento_config BEFORE INSERT OR UPDATE ON pessoas FOR EACH ROW EXECUTE FUNCTION app_documento_exclusivo();
SELECT app_fk_tenant();
-- +goose Down
DROP TRIGGER pessoas_documento_config ON pessoas;
DROP FUNCTION app_documento_exclusivo();
DROP INDEX pessoas_documento_uq;
-- Recusa a reversão se houver documentos repetidos: nunca apaga cadastros.
CREATE UNIQUE INDEX pessoas_documento_uq ON pessoas(tenant_id, papel, documento) WHERE documento IS NOT NULL AND deleted_at IS NULL;
ALTER TABLE pessoas DROP COLUMN documento_exclusivo;
ALTER TABLE itens DROP COLUMN estoque_proprio_kit;
DROP TABLE tenant_config;
