-- CD-17: «entrar como suporte» (só leitura). Desligado por padrão duas vezes: o recurso «acesso-suporte» da plataforma (CD-16) não
-- existe até o dono criar, e a empresa precisa permitir (tenant_config.suporte_permitido, falso por padrão).
-- As duas tabelas são da PLATAFORMA (sem tenant_id, como plataforma_sessoes): só o nitrous_sys acessa; a empresa só lê o histórico
-- dela por app_suporte_acessos().
-- +goose Up
ALTER TABLE tenant_config ADD COLUMN suporte_permitido boolean NOT NULL DEFAULT false;

CREATE TABLE plataforma_suporte_sessoes (
  id            uuid PRIMARY KEY,
  empresa_id    uuid NOT NULL,
  ator_id       uuid NOT NULL,
  ator_email    text NOT NULL,
  ator_nome     text NOT NULL,
  familia_id    uuid NOT NULL,  -- sessão do console do dono: saiu do console, o acesso acaba
  usuario_id    uuid NOT NULL,  -- administrador da empresa cujo ponto de vista a sessão usa
  loja_id       uuid NOT NULL,
  motivo        text NOT NULL CHECK (length(motivo) BETWEEN 10 AND 300),
  codigo_hash   text UNIQUE,    -- código de uso único que o console entrega ao ERP
  codigo_ate    timestamptz NOT NULL,
  token_hash    text UNIQUE,
  criada_em     timestamptz NOT NULL,
  expira_em     timestamptz NOT NULL,
  encerrada_em  timestamptz,
  encerrada_por text NOT NULL DEFAULT '',
  ip            text NOT NULL DEFAULT '',
  navegador     text NOT NULL DEFAULT ''
);
CREATE INDEX plataforma_suporte_empresa ON plataforma_suporte_sessoes (empresa_id, criada_em DESC);

CREATE TABLE plataforma_suporte_leituras (
  id        uuid PRIMARY KEY,
  sessao_id uuid NOT NULL REFERENCES plataforma_suporte_sessoes (id),
  lida_em   timestamptz NOT NULL,
  operacao  text NOT NULL,
  caminho   text NOT NULL
);
CREATE INDEX plataforma_suporte_leituras_sessao ON plataforma_suporte_leituras (sessao_id, lida_em);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_suporte_sessoes', 'plataforma_suporte_leituras'] LOOP
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE ON plataforma_suporte_sessoes TO nitrous_sys;
GRANT SELECT, INSERT ON plataforma_suporte_leituras TO nitrous_sys;

-- +goose StatementBegin
CREATE FUNCTION app_console_suporte_permitido(p_id uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT coalesce((SELECT suporte_permitido FROM tenant_config WHERE tenant_id = p_id), false)
$$;
-- +goose StatementEnd

-- O histórico da empresa da sessão (sem parâmetro: não dá para pedir o de outra).
-- +goose StatementBegin
CREATE FUNCTION app_suporte_acessos() RETURNS TABLE (id uuid, quem text, motivo text, criada_em timestamptz, expira_em timestamptz, encerrada_em timestamptz, consultas bigint)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT s.id, s.ator_nome, s.motivo, s.criada_em, s.expira_em, s.encerrada_em,
         (SELECT count(*) FROM plataforma_suporte_leituras l WHERE l.sessao_id = s.id)
  FROM plataforma_suporte_sessoes s WHERE app_tenant() IS NOT NULL AND s.empresa_id = app_tenant()
  ORDER BY s.criada_em DESC LIMIT 20
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_console_suporte_permitido(uuid), app_suporte_acessos() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_suporte_permitido(uuid) TO nitrous_sys;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    GRANT EXECUTE ON FUNCTION app_suporte_acessos() TO nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION app_suporte_acessos(), app_console_suporte_permitido(uuid);
DROP TABLE plataforma_suporte_leituras, plataforma_suporte_sessoes;
ALTER TABLE tenant_config DROP COLUMN suporte_permitido;
