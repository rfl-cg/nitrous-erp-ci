-- +goose Up
ALTER TABLE users ADD COLUMN email_confirmado boolean NOT NULL DEFAULT true,
                  ADD COLUMN email_pendente text;

CREATE TABLE email_codigos (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    destino text NOT NULL,
    codigo_hash bytea NOT NULL,
    criado_em timestamptz NOT NULL,
    expira_em timestamptz NOT NULL,
    erros smallint NOT NULL DEFAULT 0 CHECK (erros BETWEEN 0 AND 5),
    encerrado boolean NOT NULL DEFAULT false
);
ALTER TABLE email_codigos ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_codigos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON email_codigos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON email_codigos TO nitrous_app;
CREATE INDEX email_codigos_usuario_criacao ON email_codigos (tenant_id, user_id, criado_em DESC);
CREATE UNIQUE INDEX email_codigos_ativo ON email_codigos (tenant_id, user_id) WHERE NOT encerrado;
SELECT app_fk_tenant();

-- +goose Down
DROP TABLE email_codigos;
ALTER TABLE users DROP COLUMN email_pendente, DROP COLUMN email_confirmado;
