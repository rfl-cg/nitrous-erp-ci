-- +goose Up
-- Clientes são globais: o registro acontece antes do login e da escolha do tenant.
-- Somente o service OAuth acessa oauth_clients por SysTx; não há RLS nesta tabela.
CREATE TABLE oauth_clients (
 id uuid PRIMARY KEY, nome text NOT NULL, redirect_uris text[] NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE oauth_concessoes (
 id uuid PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES tenants(id),
 client_id uuid NOT NULL REFERENCES oauth_clients(id), user_id uuid NOT NULL REFERENCES users(id),
 loja_id uuid NOT NULL REFERENCES lojas(id), escopos text[] NOT NULL, resource text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), last_used_at timestamptz, revoked_at timestamptz
);
CREATE TABLE oauth_codigos (
 id uuid PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES tenants(id),
 concessao_id uuid NOT NULL REFERENCES oauth_concessoes(id), hash text NOT NULL UNIQUE,
 redirect_uri text NOT NULL, challenge text NOT NULL, expires_at timestamptz NOT NULL, used_at timestamptz
);
CREATE TABLE oauth_tokens (
 id uuid PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES tenants(id),
 concessao_id uuid NOT NULL REFERENCES oauth_concessoes(id), hash text NOT NULL UNIQUE,
 tipo text NOT NULL CHECK(tipo IN ('access','refresh')), expires_at timestamptz NOT NULL, used_at timestamptz
);
CREATE INDEX ON oauth_concessoes(tenant_id, user_id);
CREATE INDEX ON oauth_tokens(concessao_id);
-- +goose StatementBegin
DO $$ DECLARE t text; BEGIN
 FOREACH t IN ARRAY ARRAY['oauth_concessoes','oauth_codigos','oauth_tokens'] LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
  EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
 END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE, DELETE ON oauth_concessoes, oauth_codigos, oauth_tokens TO nitrous_app;
-- Leitura de nomes na gestão de conexões, sem expor clientes globais ao papel da aplicação.
ALTER TABLE oauth_concessoes ADD COLUMN app_nome text NOT NULL;
SELECT app_fk_tenant();

-- +goose Down
DROP TABLE oauth_tokens, oauth_codigos, oauth_concessoes, oauth_clients;
