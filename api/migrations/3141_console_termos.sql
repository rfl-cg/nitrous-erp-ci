-- CD-46 (SEG-77): termos de uso e privacidade em versões, com o aceite de cada usuário. O texto é do dono (nenhum texto legal vem no
-- sistema): sem versão publicada nada aparece em lugar nenhum. A versão publicada não muda; corrigir é publicar outra.
-- +goose Up
SET LOCAL lock_timeout = '10s';
CREATE TABLE plataforma_termos (
  id            uuid PRIMARY KEY,
  versao        integer NOT NULL UNIQUE,
  titulo        text NOT NULL CHECK (length(titulo) BETWEEN 1 AND 120),
  texto         text NOT NULL CHECK (length(texto) BETWEEN 1 AND 60000),
  publicado_em  timestamptz NOT NULL,
  publicado_por text NOT NULL,
  retirado_em   timestamptz
);
ALTER TABLE plataforma_termos ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_termos FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_termos FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_termos FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN REVOKE ALL ON plataforma_termos FROM nitrous_app; END IF;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE (retirado_em) ON plataforma_termos TO nitrous_sys;

CREATE TABLE termos_aceites (
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id) ON DELETE CASCADE,
  user_id   uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  termo_id  uuid NOT NULL REFERENCES plataforma_termos(id),
  aceito_em timestamptz NOT NULL,
  ip        text NOT NULL DEFAULT '',
  navegador text NOT NULL DEFAULT '',
  PRIMARY KEY (tenant_id, user_id, termo_id)
);
CREATE INDEX termos_aceites_termo ON termos_aceites (termo_id);
ALTER TABLE termos_aceites ENABLE ROW LEVEL SECURITY;
ALTER TABLE termos_aceites FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON termos_aceites USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
-- o aceite é prova: a aplicação grava e lê, não altera nem apaga
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN REVOKE UPDATE, DELETE ON termos_aceites FROM nitrous_app; END IF;
END $$;
-- +goose StatementEnd
-- o console só conta os aceites de cada versão
CREATE POLICY sys_conta ON termos_aceites FOR SELECT TO nitrous_sys USING (true);
GRANT SELECT (termo_id) ON termos_aceites TO nitrous_sys;
SELECT app_fk_tenant();

-- +goose Down
DROP TABLE termos_aceites, plataforma_termos;
