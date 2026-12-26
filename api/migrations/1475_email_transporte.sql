-- CON-09: por onde saem os e-mails da empresa. Uma linha por empresa: servidor do Nitrous (sistema), SMTP próprio (smtp, os dados
-- ficam em email_config), ou a conta Gmail / Outlook conectada na Central de integrações (gmail, outlook; só envio, sem leitura).
-- Sem linha, vale o que email_config.ativo diz (comportamento de antes). Os tokens NÃO ficam aqui: ficam cifrados em
-- integracoes_credenciais (cofre «nitrous-integracoes»). A linha só aponta para a conexão.
-- +goose Up
CREATE TABLE email_transporte (
  tenant_id      uuid PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  transporte     text NOT NULL CHECK (transporte IN ('sistema', 'smtp', 'gmail', 'outlook')),
  conexao_id     uuid REFERENCES integracoes_conexoes(id),
  remetente_nome text NOT NULL DEFAULT '',
  atualizado_por uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  CHECK ((transporte IN ('gmail', 'outlook')) = (conexao_id IS NOT NULL))
);
ALTER TABLE email_transporte ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_transporte FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON email_transporte USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON email_transporte TO nitrous_app;

SELECT app_fk_tenant();

CREATE INDEX email_transporte_conexao_fk_idx ON email_transporte (tenant_id, conexao_id);

-- +goose Down
DROP TABLE email_transporte;
