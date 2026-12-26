-- IA-V2-09: memória de preferências do Assistente, por pessoa. Só a pessoa vê, guarda e apaga o que é dela (o service filtra por usuario_id);
-- a empresa nunca lê o texto de outra pessoa. O texto passa pela remoção de dados pessoais antes de entrar.
-- +goose Up
CREATE TABLE ia_memoria (
  id         uuid PRIMARY KEY,
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  usuario_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  texto      text NOT NULL CHECK (length(texto) BETWEEN 1 AND 200),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ia_memoria_pessoa ON ia_memoria (tenant_id, usuario_id, created_at);
ALTER TABLE ia_memoria ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_memoria FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_memoria USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, DELETE ON ia_memoria TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE ia_memoria;
