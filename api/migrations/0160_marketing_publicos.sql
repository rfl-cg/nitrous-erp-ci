-- +goose Up
CREATE TABLE mk_publicos (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome text NOT NULL CHECK (char_length(nome) BETWEEN 1 AND 100),
  condicoes jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(condicoes) = 'array'),
  combinar text NOT NULL CHECK (combinar IN ('e','ou'))
);
CREATE UNIQUE INDEX mk_publicos_nome_uq ON mk_publicos (tenant_id, lower(nome));

ALTER TABLE mk_publicos ENABLE ROW LEVEL SECURITY;
ALTER TABLE mk_publicos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mk_publicos USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mk_publicos;
