-- +goose Up
-- CD-44: equipe do console. Pessoas com acesso limitado ao console do dono (suporte, financeiro ou somente leitura). A pessoa é um usuário
-- já existente, ligado por user_id (nunca pelo e-mail), da mesma empresa de uma conta dona. Vazia: nada muda. Só o nitrous_sys acessa.
CREATE TABLE plataforma_equipe (
  id            uuid PRIMARY KEY,
  user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  papel         text NOT NULL CHECK (papel IN ('suporte', 'financeiro', 'leitura')),
  incluido_por  uuid NOT NULL,
  incluido_em   timestamptz NOT NULL,
  removido_por  uuid,
  removido_em   timestamptz
);
-- uma inclusão valendo por pessoa; as removidas ficam como histórico
CREATE UNIQUE INDEX plataforma_equipe_vigente ON plataforma_equipe (user_id) WHERE removido_em IS NULL;
CREATE INDEX plataforma_equipe_user ON plataforma_equipe (user_id);
ALTER TABLE plataforma_equipe ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_equipe FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_equipe FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_equipe FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_equipe FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE ON plataforma_equipe TO nitrous_sys;

-- +goose Down
DROP TABLE plataforma_equipe;
