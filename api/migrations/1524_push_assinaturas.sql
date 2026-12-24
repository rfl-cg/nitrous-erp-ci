-- LX-12: Web Push. Cada linha é um aparelho (navegador) de uma pessoa que deu consentimento explícito para receber push; as
-- categorias ligadas ficam na própria linha (padrão: nenhuma, então nada sai até a pessoa marcar). Sair da conta ou remover o aparelho
-- apaga a linha; o serviço de push que responde «expirada» (404/410) também a apaga.

-- +goose Up
CREATE TABLE push_assinaturas (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL REFERENCES tenants(id),
  user_id          uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  endpoint         text NOT NULL CHECK (length(endpoint) BETWEEN 10 AND 2000),
  p256dh           text NOT NULL,
  auth             text NOT NULL,
  categorias       text[] NOT NULL DEFAULT '{}', -- categorias do sino que a pessoa aceitou receber neste aparelho
  rotulo           text NOT NULL DEFAULT '',     -- «Chrome no Android», para a pessoa reconhecer o aparelho
  criado_em        timestamptz NOT NULL DEFAULT now(),
  ultimo_envio_em  timestamptz,
  UNIQUE (tenant_id, endpoint)
);
CREATE INDEX push_assinaturas_usuario_idx ON push_assinaturas (user_id);

-- +goose StatementBegin
DO $$
BEGIN
  ALTER TABLE push_assinaturas ENABLE ROW LEVEL SECURITY;
  ALTER TABLE push_assinaturas FORCE ROW LEVEL SECURITY;
  CREATE POLICY tenant_isolation ON push_assinaturas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON push_assinaturas TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE push_assinaturas;
