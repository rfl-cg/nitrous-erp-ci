-- EMP-04: catálogo de planos (da PLATAFORMA, não de cada empresa), período de teste configurável e gancho de cobrança.
-- «plataforma_planos» não tem tenant_id de propósito (como as demais tabelas do console, migration 0270): pertence ao dono do produto.
-- A empresa não lê a tabela: lê só o próprio plano pela função app_plano_empresa(). Limite vazio (NULL) = sem limite.
-- Durante o teste (situacao = 'teste') a empresa usa tudo, sem os limites do plano (decisão registrada em PENDENCIAS.md); os limites valem
-- quando a situação passa a «ativa». Teste vencido NÃO apaga nada: a API fica só para leitura (guarda de sessão), a partir de EMP-04.
-- Empresa que JÁ EXISTE não ganha prazo nem bloqueio: esta migration tira o fim do teste delas e as marca «sem_limites», até o dono do
-- produto mudar o plano (ou ativar a empresa) pelo console.
-- +goose Up

CREATE TABLE plataforma_planos (
  codigo         text PRIMARY KEY CHECK (codigo ~ '^[a-z][a-z0-9_]{1,31}$'),
  nome           text NOT NULL CHECK (char_length(btrim(nome)) BETWEEN 2 AND 60),
  descricao      text NOT NULL DEFAULT '' CHECK (char_length(descricao) <= 300),
  max_usuarios   integer CHECK (max_usuarios IS NULL OR max_usuarios >= 1),
  max_lojas      integer CHECK (max_lojas IS NULL OR max_lojas >= 1),
  modulos        text[] NOT NULL DEFAULT '{}',   -- vazio = todos os módulos (a restrição por módulo entra com a cobrança, P-03)
  ordem          integer NOT NULL DEFAULT 0,
  ativo          boolean NOT NULL DEFAULT true,
  atualizado_em  timestamptz NOT NULL DEFAULT now()
);
INSERT INTO plataforma_planos (codigo, nome, descricao, max_usuarios, max_lojas, ordem) VALUES
  ('essencial', 'Essencial', 'Para quem está começando: uma loja e uma equipe pequena.', 3, 1, 1),
  ('pro', 'Pro', 'Mais lojas e mais gente na equipe.', 10, 3, 2),
  ('plus', 'Plus', 'Sem limite de lojas e usuários.', NULL, NULL, 3);

ALTER TABLE plataforma_planos ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_planos FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_planos FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_planos FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_planos FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE ON plataforma_planos TO nitrous_sys;
-- As funções SECURITY DEFINER abaixo leem a tabela como dono (FORCE RLS vale para o dono também): policy de leitura só para elas.
CREATE POLICY ler_catalogo ON plataforma_planos FOR SELECT TO CURRENT_USER USING (true);

-- A empresa pode ter qualquer plano ATIVO do catálogo (e não só os três de fábrica).
ALTER TABLE tenants DROP CONSTRAINT IF EXISTS tenants_plano_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_plano_fk FOREIGN KEY (plano) REFERENCES plataforma_planos (codigo);

-- Gancho da cobrança (P-03, ainda não existe): quem cobrar grava aqui. Nada neste ciclo lê ou decide por este campo.
ALTER TABLE tenants ADD COLUMN cobranca_status text NOT NULL DEFAULT 'nenhuma'
  CHECK (cobranca_status IN ('nenhuma', 'pendente', 'em_dia', 'atrasada'));

-- Empresas que existem antes desta migration: sem prazo (nada de só leitura nem aviso) e sem limites do plano.
ALTER TABLE tenants ADD COLUMN sem_limites boolean NOT NULL DEFAULT false;
UPDATE tenants SET sem_limites = true, teste_ate = NULL;

-- Mudar o plano, ou ativar quem estava em teste, encerra a isenção (a função é a da 0270, com a coluna nova).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_console_tenant_atualizar(p_id uuid, p_situacao text, p_plano text, p_teste_ate timestamptz) RETURNS void
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  UPDATE tenants SET situacao_em = CASE WHEN situacao IS DISTINCT FROM p_situacao THEN now() ELSE situacao_em END,
         sem_limites = sem_limites AND plano = p_plano AND NOT (situacao = 'teste' AND p_situacao = 'ativa'),
         situacao = p_situacao, plano = p_plano, teste_ate = p_teste_ate WHERE id = p_id
$$;
-- +goose StatementEnd

-- A empresa não muda o próprio plano, situação, fim do teste, isenção nem situação de cobrança: só o console (funções app_console_*) escreve
-- estas colunas. O nitrous_app perde o UPDATE da tabela e fica com o das demais colunas (nenhum caminho da aplicação grava estas). Coluna
-- nova em «tenants» que a aplicação atualize precisa do próprio GRANT UPDATE (coluna) na migration que a cria.
-- +goose StatementBegin
DO $$
DECLARE cols text;
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    SELECT string_agg(quote_ident(attname), ', ') INTO cols FROM pg_attribute
      WHERE attrelid = 'tenants'::regclass AND attnum > 0 AND NOT attisdropped AND attname NOT IN ('situacao', 'plano', 'teste_ate', 'cobranca_status', 'sem_limites');
    REVOKE UPDATE ON tenants FROM nitrous_app;
    EXECUTE format('GRANT UPDATE (%s) ON tenants TO nitrous_app', cols);
  END IF;
END $$;
-- +goose StatementEnd

-- Dias do teste de uma empresa nova (configurável pelo dono no console; padrão 14).
INSERT INTO plataforma_config (chave, valor) VALUES ('teste_dias', '14') ON CONFLICT (chave) DO NOTHING;
CREATE POLICY ler_teste_dias ON plataforma_config FOR SELECT TO CURRENT_USER USING (chave = 'teste_dias');

-- +goose StatementBegin
CREATE FUNCTION app_teste_dias() RETURNS integer
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT coalesce((SELECT CASE WHEN valor ~ '^[0-9]{1,3}$' THEN valor::integer END FROM plataforma_config WHERE chave = 'teste_dias'), 14)
$$;
-- +goose StatementEnd

-- O plano da empresa da sessão (app_tenant()): situação, fim do teste e limites. Só devolve a linha da própria empresa.
-- +goose StatementBegin
CREATE FUNCTION app_plano_empresa() RETURNS TABLE (situacao text, plano text, plano_nome text, teste_ate timestamptz, max_usuarios integer, max_lojas integer, modulos text[], cobranca_status text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.situacao, t.plano, coalesce(p.nome, t.plano), t.teste_ate,
         CASE WHEN NOT t.sem_limites THEN p.max_usuarios END, CASE WHEN NOT t.sem_limites THEN p.max_lojas END,
         coalesce(p.modulos, '{}'), t.cobranca_status
  FROM tenants t LEFT JOIN plataforma_planos p ON p.codigo = t.plano WHERE t.id = app_tenant()
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_teste_dias(), app_plano_empresa() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_teste_dias(), app_plano_empresa() TO nitrous_app, nitrous_sys;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN GRANT UPDATE ON tenants TO nitrous_app; END IF;
END $$;
-- +goose StatementEnd
DROP FUNCTION app_plano_empresa(), app_teste_dias();
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_console_tenant_atualizar(p_id uuid, p_situacao text, p_plano text, p_teste_ate timestamptz) RETURNS void
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  UPDATE tenants SET situacao_em = CASE WHEN situacao IS DISTINCT FROM p_situacao THEN now() ELSE situacao_em END,
         situacao = p_situacao, plano = p_plano, teste_ate = p_teste_ate WHERE id = p_id
$$;
-- +goose StatementEnd
ALTER TABLE tenants DROP COLUMN sem_limites;
DROP POLICY ler_teste_dias ON plataforma_config;
DELETE FROM plataforma_config WHERE chave = 'teste_dias';
ALTER TABLE tenants DROP COLUMN cobranca_status;
ALTER TABLE tenants DROP CONSTRAINT tenants_plano_fk;
ALTER TABLE tenants ADD CONSTRAINT tenants_plano_check CHECK (plano IN ('essencial', 'pro', 'plus'));
DROP TABLE plataforma_planos;
