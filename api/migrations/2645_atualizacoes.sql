-- CD-24: componentes do sistema com a versão nova e as falhas conhecidas de cada um (console do dono). Tabela da PLATAFORMA, sem
-- tenant_id: não guarda dado de empresa, só nome e versão de biblioteca.
-- +goose Up
CREATE TABLE plataforma_atualizacoes (
  ecossistema   text NOT NULL CHECK (ecossistema IN ('go', 'npm', 'postgres')),
  nome          text NOT NULL CHECK (char_length(nome) BETWEEN 1 AND 214),
  area          text NOT NULL CHECK (area IN ('servidor', 'interface')),
  atual         text NOT NULL,
  nova          text NOT NULL DEFAULT '',
  motivo        text NOT NULL DEFAULT '' CHECK (motivo IN ('', 'seguranca', 'correcoes', 'recursos', 'maior')),
  gravidade     text NOT NULL DEFAULT '' CHECK (gravidade IN ('', 'baixa', 'moderada', 'alta', 'critica')),
  risco         text NOT NULL DEFAULT '' CHECK (risco IN ('', 'baixo', 'medio', 'alto')),
  falhas        text[] NOT NULL DEFAULT '{}',
  conferido_em  timestamptz, -- última consulta boa da versão nova
  falhas_em     timestamptz, -- última consulta boa das falhas conhecidas
  issue         integer,
  issue_versao  text NOT NULL DEFAULT '',
  PRIMARY KEY (ecossistema, nome)
);

ALTER TABLE plataforma_atualizacoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_atualizacoes FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_atualizacoes FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_atualizacoes FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_atualizacoes FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_atualizacoes TO nitrous_sys;

-- +goose Down
DROP TABLE plataforma_atualizacoes;
