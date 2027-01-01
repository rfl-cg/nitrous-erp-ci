-- ALE-71A: o que o console sabe das rotinas do servidor (quando foi programada pela primeira vez e quando rodou por último), para
-- avisar a que nunca executou. Tabela da plataforma, sem tenant_id, fechada ao papel da aplicação.
-- +goose Up
SET LOCAL lock_timeout = '10s';
CREATE TABLE plataforma_tarefas (
  nome          text PRIMARY KEY CHECK (length(nome) BETWEEN 1 AND 200),
  registrada_em timestamptz NOT NULL,
  ultima_em     timestamptz
);
ALTER TABLE plataforma_tarefas ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_tarefas FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_tarefas FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_tarefas FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_tarefas FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_tarefas TO nitrous_sys;

-- +goose Down
DROP TABLE plataforma_tarefas;
