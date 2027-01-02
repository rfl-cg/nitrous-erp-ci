-- CD-40: interessados, propostas e origem de cada cliente (tabela da plataforma, só do dono) e a chave que o dono usa para fechar o
-- cadastro público. Sem a chave em plataforma_config o cadastro segue como o ambiente manda (NITROUS_CADASTRO_ABERTO).
-- Os interessados têm dados pessoais (nome, telefone, e-mail): só o nitrous_sys lê; o dono exclui pela tela e, quando a empresa
-- cliente é apagada, o registro dela sai junto.
-- +goose Up
SET LOCAL lock_timeout = '10s';
CREATE TABLE plataforma_interessados (
  id                      uuid PRIMARY KEY,
  nome                    text NOT NULL CHECK (length(nome) BETWEEN 2 AND 120),
  contato                 text NOT NULL DEFAULT '' CHECK (length(contato) <= 120),
  telefone                text NOT NULL DEFAULT '' CHECK (length(telefone) <= 30),
  email                   text NOT NULL DEFAULT '' CHECK (length(email) <= 254),
  origem                  text NOT NULL CHECK (origem IN ('indicacao', 'site', 'anuncio', 'evento', 'contato_direto', 'outro')),
  indicado_por_empresa_id uuid REFERENCES tenants (id) ON DELETE SET NULL,
  indicado_por            text NOT NULL DEFAULT '' CHECK (length(indicado_por) <= 120),
  estagio                 text NOT NULL CHECK (estagio IN ('novo', 'em_contato', 'proposta', 'fechado', 'perdido')),
  valor_proposta          numeric(12, 2) CHECK (valor_proposta >= 0),
  observacao              text NOT NULL DEFAULT '' CHECK (length(observacao) <= 1000),
  proximo_contato         date,
  -- a empresa cliente que este interessado virou: dela sai a origem de cada cliente
  empresa_id              uuid UNIQUE REFERENCES tenants (id) ON DELETE CASCADE,
  criado_em               timestamptz NOT NULL,
  atualizado_em           timestamptz NOT NULL
);
CREATE INDEX plataforma_interessados_indicador ON plataforma_interessados (indicado_por_empresa_id);
ALTER TABLE plataforma_interessados ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_interessados FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_interessados FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_interessados FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_interessados FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_interessados TO nitrous_sys;

-- A função lê a chave como dona da migration (FORCE RLS): precisa da sua própria policy.
CREATE POLICY ler_cadastro_publico ON plataforma_config FOR SELECT TO CURRENT_USER USING (chave = 'cadastro_publico');
-- +goose StatementBegin
CREATE FUNCTION app_cadastro_publico() RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT NOT EXISTS (SELECT 1 FROM plataforma_config WHERE chave = 'cadastro_publico' AND valor = '0')
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_cadastro_publico() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_cadastro_publico() TO nitrous_app, nitrous_sys;
SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_cadastro_publico();
DROP POLICY ler_cadastro_publico ON plataforma_config;
DELETE FROM plataforma_config WHERE chave = 'cadastro_publico';
DROP TABLE plataforma_interessados;
