-- +goose Up
CREATE TABLE politica_ia_rascunhos (
 tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
 sujeito_tipo text NOT NULL CHECK (sujeito_tipo IN ('grupo','usuario')),
 sujeito_id uuid NOT NULL,
 versao bigint NOT NULL,
 dados jsonb NOT NULL,
 PRIMARY KEY(tenant_id,sujeito_tipo,sujeito_id)
);
ALTER TABLE politica_ia_rascunhos ENABLE ROW LEVEL SECURITY;
ALTER TABLE politica_ia_rascunhos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON politica_ia_rascunhos USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());
GRANT SELECT,INSERT,UPDATE ON politica_ia_rascunhos TO nitrous_app;
SELECT app_fk_tenant();
-- +goose Down
DROP TABLE politica_ia_rascunhos;
