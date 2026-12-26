-- +goose Up
-- A política é copiada na abertura. NULL preserva as aprovações legadas.
ALTER TABLE alcada_regras ADD COLUMN fluxo jsonb CHECK (jsonb_typeof(fluxo)='object');
ALTER TABLE aprovacoes
 DROP CONSTRAINT aprovacoes_estado_check,
 ADD CONSTRAINT aprovacoes_estado_check CHECK (estado IN ('pendente','aprovada','rejeitada','cancelada','expirada','invalidada','escalada','consumida')),
 ADD COLUMN fluxo jsonb,
 ADD COLUMN nivel int NOT NULL DEFAULT 1,
 ADD COLUMN beneficiario_id uuid REFERENCES users(id),
 ADD COLUMN expira_em timestamptz,
 ADD COLUMN escalar_em timestamptz,
 ADD COLUMN escalada_de uuid REFERENCES aprovacoes(id),
 ADD COLUMN hash_alvo bytea,
 ADD COLUMN canal_decisao text;
CREATE INDEX aprovacoes_prazo ON aprovacoes(tenant_id,expira_em) WHERE expira_em IS NOT NULL;
CREATE TABLE aprovacao_votos (
 tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
 aprovacao_id uuid NOT NULL REFERENCES aprovacoes(id),
 nivel int NOT NULL,
 usuario_id uuid NOT NULL REFERENCES users(id),
 aprovado boolean NOT NULL,
 canal text NOT NULL,
 ip text, aparelho text,
 criado_em timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(aprovacao_id,nivel,usuario_id), UNIQUE(aprovacao_id,usuario_id)
);
CREATE TABLE aprovacao_substitutos (
 tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
 titular_id uuid NOT NULL REFERENCES users(id),
 usuario_id uuid NOT NULL REFERENCES users(id),
 tipo text NOT NULL,
 inicio timestamptz NOT NULL, fim timestamptz NOT NULL,
 delegacao boolean NOT NULL DEFAULT false,
 id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
 criado_por uuid REFERENCES users(id),
 CHECK(inicio<fim AND titular_id<>usuario_id),
 PRIMARY KEY(titular_id,usuario_id,tipo,inicio)
);
ALTER TABLE aprovacao_votos ENABLE ROW LEVEL SECURITY;
ALTER TABLE aprovacao_substitutos ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON aprovacao_votos USING(tenant_id=app_tenant()) WITH CHECK(tenant_id=app_tenant());
CREATE POLICY tenant_isolation ON aprovacao_substitutos USING(tenant_id=app_tenant()) WITH CHECK(tenant_id=app_tenant());
GRANT SELECT, INSERT ON aprovacao_votos TO nitrous_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON aprovacao_substitutos TO nitrous_app;
SELECT app_fk_tenant();
-- +goose Down
DROP TABLE aprovacao_votos, aprovacao_substitutos;
UPDATE aprovacoes SET estado='cancelada' WHERE estado IN ('expirada','invalidada','escalada','consumida');
ALTER TABLE aprovacoes DROP CONSTRAINT aprovacoes_estado_check,
 ADD CONSTRAINT aprovacoes_estado_check CHECK (estado IN ('pendente','aprovada','rejeitada','cancelada'));
ALTER TABLE aprovacoes DROP COLUMN fluxo, DROP COLUMN nivel, DROP COLUMN beneficiario_id, DROP COLUMN expira_em, DROP COLUMN escalar_em, DROP COLUMN escalada_de, DROP COLUMN hash_alvo, DROP COLUMN canal_decisao;
ALTER TABLE alcada_regras DROP COLUMN fluxo;
