-- +goose Up
-- YT-04: verificação em duas etapas (TOTP, RFC 6238). O segredo fica cifrado (AES-256-GCM, platform/segredo, com o usuário
-- como contexto) e os códigos de recuperação só como hash (Argon2id). Uma linha por usuário em usuario_2fa: sem
-- ativada_em, a configuração ainda não foi confirmada e não vale para entrar. O isolamento entre empresas é por RLS; o
-- fluxo de entrada (sem empresa ainda) usa o nitrous_sys, com grants e policies explícitos abaixo.
CREATE TABLE usuario_2fa (
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  segredo      bytea NOT NULL,
  ativada_em   timestamptz,
  ultimo_passo bigint NOT NULL DEFAULT 0,
  criada_em    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id)
);
CREATE INDEX ON usuario_2fa (tenant_id);

CREATE TABLE usuario_2fa_codigos (
  id         uuid PRIMARY KEY,
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  hash       text NOT NULL,
  usado_em   timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON usuario_2fa_codigos (tenant_id, user_id);

ALTER TABLE usuario_2fa ENABLE ROW LEVEL SECURITY;
ALTER TABLE usuario_2fa_codigos ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON usuario_2fa USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE POLICY tenant_isolation ON usuario_2fa_codigos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

GRANT SELECT, INSERT, UPDATE, DELETE ON usuario_2fa, usuario_2fa_codigos TO nitrous_app;

-- Grupos: «Exigir verificação em duas etapas». Vale no próximo acesso; não derruba sessões abertas.
ALTER TABLE grupos_acesso ADD COLUMN exige_2fa boolean NOT NULL DEFAULT false;

SELECT app_fk_tenant();

-- Entrada sem sessão (nitrous_sys): lê e grava o segredo e os códigos da própria pessoa, nunca apaga o segredo (isso é da conta
-- e da redefinição, como nitrous_app). Uma policy por comando, como na 0038. O GRANT em grupos_acesso é o que a 0038 não deu:
-- a entrada precisa saber se o grupo exige e como ele se chama.
GRANT SELECT, INSERT, UPDATE ON usuario_2fa TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE, DELETE ON usuario_2fa_codigos TO nitrous_sys;
GRANT SELECT (nome, exige_2fa) ON grupos_acesso TO nitrous_sys;
CREATE POLICY sys_ler ON usuario_2fa FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON usuario_2fa FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE POLICY sys_atualizar ON usuario_2fa FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);
CREATE POLICY sys_ler ON usuario_2fa_codigos FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON usuario_2fa_codigos FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE POLICY sys_atualizar ON usuario_2fa_codigos FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);
CREATE POLICY sys_apagar ON usuario_2fa_codigos FOR DELETE TO nitrous_sys USING (true);

-- +goose Down
ALTER TABLE grupos_acesso DROP COLUMN exige_2fa;
DROP TABLE usuario_2fa_codigos;
DROP TABLE usuario_2fa;
