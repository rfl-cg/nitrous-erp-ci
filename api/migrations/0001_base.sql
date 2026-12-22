-- +goose Up
-- Base da plataforma: empresas (tenants), lojas, usuários, grupos de acesso, tokens, chaves de API e auditoria.

-- +goose StatementBegin
CREATE FUNCTION app_tenant() RETURNS uuid LANGUAGE sql STABLE AS
$$ SELECT NULLIF(current_setting('app.tenant_id', true), '')::uuid $$;
-- +goose StatementEnd

CREATE TABLE tenants (
  id          uuid PRIMARY KEY,
  nome        text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE lojas (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  nome          text NOT NULL,
  razao_social  text,
  cnpj          text,
  ativo         boolean NOT NULL DEFAULT true,
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON lojas (tenant_id);

CREATE TABLE grupos_acesso (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  permissoes  text[] NOT NULL DEFAULT '{}',
  sistema     boolean NOT NULL DEFAULT false,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE users (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  email          text NOT NULL,
  senha_hash     text NOT NULL,
  nome           text NOT NULL,
  ativo          boolean NOT NULL DEFAULT true,
  grupo_id       uuid NOT NULL REFERENCES grupos_acesso(id),
  ultimo_login   timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_uq ON users (lower(email));
CREATE INDEX ON users (tenant_id);

CREATE TABLE user_lojas (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  loja_id    uuid NOT NULL REFERENCES lojas(id) ON DELETE CASCADE,
  PRIMARY KEY (user_id, loja_id)
);

CREATE TABLE refresh_tokens (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash   text NOT NULL UNIQUE,
  loja_id      uuid NOT NULL,
  expires_at   timestamptz NOT NULL,
  revoked_at   timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE api_keys (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  nome          text NOT NULL,
  prefixo       text NOT NULL UNIQUE,
  hash          text NOT NULL,
  escopos       text[] NOT NULL,
  loja_id       uuid NOT NULL REFERENCES lojas(id),
  created_by    uuid REFERENCES users(id),
  last_used_at  timestamptz,
  revoked_at    timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE audit_log (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  entidade     text NOT NULL,
  entidade_id  uuid,
  acao         text NOT NULL,
  ator_tipo    text NOT NULL,
  ator_id      uuid,
  ator_nome    text,
  canal        text NOT NULL,
  dados        jsonb,
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON audit_log (tenant_id, entidade, entidade_id, created_at DESC);

CREATE TABLE contadores (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  entidade   text NOT NULL,
  valor      bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (tenant_id, entidade)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['lojas','grupos_acesso','users','user_lojas','refresh_tokens','api_keys','audit_log','contadores'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_self ON tenants USING (id = app_tenant());

-- +goose Down
DROP TABLE contadores, audit_log, api_keys, refresh_tokens, user_lojas, users, grupos_acesso, lojas, tenants;
DROP FUNCTION app_tenant();
