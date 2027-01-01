-- CD-31: disponibilidade medida de dentro do servidor. Uma linha por dia com os minutos em que a API respondeu e o banco aceitou
-- a gravação; minuto sem registro é indisponibilidade. Tabela da plataforma, fechada ao papel da aplicação.
-- +goose Up
SET LOCAL lock_timeout = '10s';

CREATE TABLE plataforma_disponibilidade (
  dia              date PRIMARY KEY,
  primeiro_minuto  timestamptz NOT NULL,
  ultimo_minuto    timestamptz NOT NULL,
  minutos_ok       integer NOT NULL DEFAULT 0 CHECK (minutos_ok BETWEEN 0 AND 1500),
  minutos_manutencao integer NOT NULL DEFAULT 0 CHECK (minutos_manutencao BETWEEN 0 AND 1500) -- medidos durante manutenção programada
);
ALTER TABLE plataforma_disponibilidade ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_disponibilidade FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_disponibilidade FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_disponibilidade FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_disponibilidade FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_disponibilidade TO nitrous_sys;
SELECT app_fk_tenant();

-- +goose Down
DROP TABLE plataforma_disponibilidade;
