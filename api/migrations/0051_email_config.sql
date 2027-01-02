-- +goose Up
-- SMTP próprio da empresa (CF-08). Uma linha por empresa. A senha só existe cifrada (cofre platform/segredo, com
-- o tenant como contexto) e nunca volta pela API, pelo MCP ou pelo log. Sem linha, ou com ativo = false, os e-mails
-- da empresa saem pelo servidor da plataforma.
CREATE TABLE email_config (
  tenant_id       uuid PRIMARY KEY REFERENCES tenants(id),
  ativo           boolean NOT NULL DEFAULT false,
  host            text NOT NULL,
  porta           integer NOT NULL CHECK (porta BETWEEN 1 AND 65535),
  seguranca       text NOT NULL CHECK (seguranca IN ('tls','starttls','nenhuma')),
  usuario         text NOT NULL DEFAULT '',
  senha_cifrada   bytea,
  remetente_email text NOT NULL,
  remetente_nome  text NOT NULL DEFAULT '',
  atualizado_por  uuid,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE email_config ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON email_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE email_config;
