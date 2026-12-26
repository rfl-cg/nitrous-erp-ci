-- P-01b: escrita pelo MCP com aprovação humana. Por empresa: o que cada tipo de ação dos agentes (chave de API e OAuth) faz
-- (liberar, pedir aprovação ou bloquear), em quantas horas o pedido expira e se a pessoa que conectou o agente pode aprovar
-- o que ele pediu. Sem linha, vale o padrão do sistema: tudo que escreve pede aprovação e a nota fiscal fica bloqueada.

-- +goose Up
CREATE TABLE mcp_config (
  tenant_id       uuid PRIMARY KEY REFERENCES tenants(id),
  expira_horas    int NOT NULL DEFAULT 24 CHECK (expira_horas BETWEEN 1 AND 168),
  dono_aprova     boolean NOT NULL DEFAULT true, -- quem conectou o agente pode aprovar o pedido dele (outra pessoa sempre pode)
  por_id          uuid,
  por_nome        text NOT NULL DEFAULT '',
  atualizado_em   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE mcp_regras (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL REFERENCES tenants(id),
  classe          text NOT NULL,
  modo            text NOT NULL CHECK (modo IN ('liberar', 'pedir', 'bloquear')),
  por_id          uuid,
  por_nome        text NOT NULL DEFAULT '',
  atualizado_em   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, classe)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['mcp_config','mcp_regras'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON mcp_config, mcp_regras TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mcp_regras, mcp_config;
