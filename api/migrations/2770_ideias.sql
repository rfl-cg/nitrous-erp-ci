-- CD-25: quadro «Ideias e novas funções» do console do dono. Tabelas da plataforma (sem tenant_id), fechadas ao papel da aplicação.
-- A coluna «Em construção» e «No ar» vem das etiquetas da issue (issue_situacao é a última leitura do GitHub), nunca da mão.
-- +goose Up
CREATE TABLE plataforma_ideias (
  id             uuid PRIMARY KEY,
  titulo         text NOT NULL CHECK (char_length(titulo) BETWEEN 3 AND 120),
  texto          text NOT NULL DEFAULT '' CHECK (char_length(texto) <= 4000),
  estado         text NOT NULL DEFAULT 'sugerida' CHECK (estado IN ('sugerida','em_analise','aprovada','descartada')),
  esforco        text CHECK (esforco IN ('baixo','medio','alto')),
  valor          text CHECK (valor IN ('baixo','medio','alto')),
  origem         text NOT NULL DEFAULT 'console' CHECK (origem IN ('console','github')),
  issue_numero   integer UNIQUE CHECK (issue_numero > 0),
  issue_situacao text NOT NULL DEFAULT '' CHECK (issue_situacao IN ('','nova','em_construcao','em_producao','fechada')),
  imagem         text NOT NULL DEFAULT '',
  audio          text NOT NULL DEFAULT '',
  versao         integer NOT NULL DEFAULT 1,
  criado_em      timestamptz NOT NULL,
  atualizado_em  timestamptz NOT NULL
);
CREATE TABLE plataforma_ideias_empresas (
  ideia_id   uuid NOT NULL REFERENCES plataforma_ideias(id) ON DELETE CASCADE,
  empresa_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  PRIMARY KEY (ideia_id, empresa_id)
);
-- +goose StatementBegin
DO $$ DECLARE t text; BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_ideias','plataforma_ideias_empresas'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_ideias, plataforma_ideias_empresas TO nitrous_sys;
-- nome fantasia (Dados da empresa) e nome de remetente dos e-mails: o texto enviado ao GitHub não leva nome de empresa.
-- +goose StatementBegin
CREATE FUNCTION app_console_nomes_empresas() RETURNS SETOF text
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT fantasia FROM fiscal_lojas WHERE fantasia <> ''
  UNION SELECT remetente_nome FROM email_config WHERE remetente_nome <> ''
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_console_nomes_empresas() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_nomes_empresas() TO nitrous_sys;
SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_console_nomes_empresas();
DROP TABLE plataforma_ideias_empresas, plataforma_ideias;
