-- CD-47: vínculo entre o motivo de uma issue (origem + chave) e o número dela no GitHub. O mesmo motivo abre uma issue só: a linha é
-- reservada antes de chamar o GitHub, então duas réplicas ou duas tentativas não criam duas. Tabela da plataforma (console do dono),
-- sem tenant_id, fechada ao papel da aplicação.
-- +goose Up
CREATE TABLE plataforma_issues_vinculos (
  origem       text NOT NULL CHECK (origem ~ '^[a-z_]{2,20}$'),
  chave        text NOT NULL CHECK (char_length(chave) BETWEEN 1 AND 200),
  numero       integer CHECK (numero IS NULL OR numero > 0),   -- vazio = reservada, ainda sem número
  automatica   boolean NOT NULL DEFAULT false,                 -- aberta pela regra, sem clique: conta no teto por hora
  criado_em    timestamptz NOT NULL DEFAULT now(),
  reservado_em timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (origem, chave)
);
ALTER TABLE plataforma_issues_vinculos ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_issues_vinculos FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_issues_vinculos FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_issues_vinculos FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_issues_vinculos FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE ON plataforma_issues_vinculos TO nitrous_sys;

-- +goose Down
DROP TABLE plataforma_issues_vinculos;
