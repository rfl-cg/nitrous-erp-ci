-- +goose Up
-- Painel (D-01): layouts de widgets salvos por usuário. O isolamento entre empresas é por RLS;
-- o isolamento entre usuários da mesma empresa é do service (WHERE user_id = principal).
CREATE TABLE painel_layouts (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  nome        text NOT NULL CHECK (char_length(nome) BETWEEN 1 AND 40),
  itens       jsonb NOT NULL DEFAULT '{"versao":1,"itens":[]}'::jsonb,
  padrao      boolean NOT NULL DEFAULT false,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX painel_layouts_nome_uq ON painel_layouts (tenant_id, user_id, lower(nome));
CREATE UNIQUE INDEX painel_layouts_padrao_uq ON painel_layouts (tenant_id, user_id) WHERE padrao;
CREATE INDEX painel_layouts_user_idx ON painel_layouts (tenant_id, user_id, created_at);

ALTER TABLE painel_layouts ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON painel_layouts USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE painel_layouts;
