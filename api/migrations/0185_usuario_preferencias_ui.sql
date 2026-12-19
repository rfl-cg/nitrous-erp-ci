-- +goose Up
-- RV-09: preferências de tela de cada pessoa, salvas na conta (valem em todos os aparelhos). Uma linha por chave;
-- as chaves e o formato de cada valor são uma lista fechada no service (hoje só «dock»). Sem linha = o padrão.
-- O isolamento entre empresas é por RLS; o isolamento entre pessoas da mesma empresa é do service (user_id = sessão).
CREATE TABLE usuario_preferencias_ui (
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  chave         text NOT NULL CHECK (chave ~ '^[a-z][a-z0-9_]{0,39}$'),
  valor         jsonb NOT NULL,
  atualizado_em timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id, chave)
);

ALTER TABLE usuario_preferencias_ui ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON usuario_preferencias_ui USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

GRANT SELECT, INSERT, UPDATE, DELETE ON usuario_preferencias_ui TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE usuario_preferencias_ui;
