-- +goose Up
-- TAG-01: tags livres do produto (várias por item, cor opcional), com o mesmo motor das etiquetas de cliente (platform/tags).
CREATE TABLE item_tags (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome text NOT NULL CHECK (char_length(nome) BETWEEN 1 AND 80),
  cor text NOT NULL DEFAULT '' CHECK (cor = '' OR cor ~ '^#[0-9a-fA-F]{6}$')
);
CREATE UNIQUE INDEX item_tags_nome_uq ON item_tags (tenant_id, lower(nome));
ALTER TABLE item_tags ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_tags FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON item_tags USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());

CREATE TABLE item_tag_vinculos (
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  item_id uuid NOT NULL REFERENCES itens(id) ON DELETE CASCADE,
  etiqueta_id uuid NOT NULL REFERENCES item_tags(id) ON DELETE CASCADE,
  PRIMARY KEY (tenant_id, item_id, etiqueta_id)
);
CREATE INDEX item_tag_vinculos_tag_idx ON item_tag_vinculos (tenant_id, etiqueta_id, item_id);
ALTER TABLE item_tag_vinculos ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_tag_vinculos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON item_tag_vinculos USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE item_tag_vinculos, item_tags;
