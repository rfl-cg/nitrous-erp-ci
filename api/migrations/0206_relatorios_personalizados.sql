-- R-14: relatórios personalizados. O usuário escolhe uma fonte (um relatório do catálogo), colunas, filtros, agrupamento, tabela
-- dinâmica por mês e fórmulas, e salva o layout. A definição fica em jsonb (validada no service); quem pode ver vem de
-- «visibilidade»: só o dono, todos com acesso à fonte, ou os grupos de acesso escolhidos. Nada aqui dá acesso a dado: quem abre o
-- relatório roda a fonte com as próprias permissões.
-- +goose Up
CREATE TABLE relatorios_personalizados (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome            text NOT NULL CHECK (length(btrim(nome)) BETWEEN 1 AND 80),
  fonte           text NOT NULL,
  definicao       jsonb NOT NULL,
  visibilidade    text NOT NULL DEFAULT 'eu' CHECK (visibilidade IN ('eu', 'todos', 'grupos')),
  criado_por      uuid NOT NULL,
  criado_por_nome text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX relatorios_personalizados_nome ON relatorios_personalizados (tenant_id, criado_por, lower(btrim(nome)));
CREATE INDEX relatorios_personalizados_recentes ON relatorios_personalizados (tenant_id, updated_at DESC);
ALTER TABLE relatorios_personalizados ENABLE ROW LEVEL SECURITY;
ALTER TABLE relatorios_personalizados FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON relatorios_personalizados USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE relatorios_personalizados_grupos (
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  relatorio_id uuid NOT NULL REFERENCES relatorios_personalizados(id) ON DELETE CASCADE,
  grupo_id     uuid NOT NULL REFERENCES grupos_acesso(id) ON DELETE CASCADE,
  PRIMARY KEY (relatorio_id, grupo_id)
);
CREATE INDEX relatorios_personalizados_grupos_grupo ON relatorios_personalizados_grupos (grupo_id);
ALTER TABLE relatorios_personalizados_grupos ENABLE ROW LEVEL SECURITY;
ALTER TABLE relatorios_personalizados_grupos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON relatorios_personalizados_grupos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE relatorios_personalizados_grupos;
DROP TABLE relatorios_personalizados;
