-- +goose Up
CREATE TABLE cliente_etiquetas (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome text NOT NULL CHECK (char_length(nome) BETWEEN 1 AND 80)
);
CREATE UNIQUE INDEX cliente_etiquetas_nome_uq ON cliente_etiquetas (tenant_id, lower(nome));
ALTER TABLE cliente_etiquetas ENABLE ROW LEVEL SECURITY;
ALTER TABLE cliente_etiquetas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cliente_etiquetas USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());

CREATE TABLE cliente_etiqueta_vinculos (
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  cliente_id uuid NOT NULL REFERENCES pessoas(id) ON DELETE CASCADE,
  etiqueta_id uuid NOT NULL REFERENCES cliente_etiquetas(id) ON DELETE CASCADE,
  PRIMARY KEY (tenant_id, cliente_id, etiqueta_id)
);
CREATE INDEX cliente_etiqueta_vinculos_etiqueta_idx ON cliente_etiqueta_vinculos (tenant_id, etiqueta_id, cliente_id);
ALTER TABLE cliente_etiqueta_vinculos ENABLE ROW LEVEL SECURITY;
ALTER TABLE cliente_etiqueta_vinculos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cliente_etiqueta_vinculos USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE cliente_etiqueta_vinculos, cliente_etiquetas;
