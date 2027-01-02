-- SAAS-02: serviço único de liberação, só observando (docs/notas-pacote/saas-02.md). Nada aqui bloqueia, esconde ou cobra: guarda as liberações
-- por empresa e a contagem do que SERIA bloqueado. Toda empresa que já existe recebe a liberação de todos os serviços.
-- +goose Up

CREATE TABLE plataforma_liberacoes (
  id                uuid PRIMARY KEY,
  empresa_id        uuid NOT NULL,
  servico           text NOT NULL CHECK (servico = '*' OR servico ~ '^[a-z][a-z0-9_]{1,31}$'),
  origem            text NOT NULL CHECK (origem IN ('adicional', 'manual', 'cupom')),
  ate               timestamptz,
  motivo            text NOT NULL,
  criado_em         timestamptz NOT NULL DEFAULT now(),
  criado_por        uuid,
  revogado_em       timestamptz,
  revogado_por      uuid,
  revogacao_motivo  text
);
-- uma liberação em aberto por empresa, serviço e origem; a retirada fica no histórico
CREATE UNIQUE INDEX plataforma_liberacoes_ativa_uq ON plataforma_liberacoes (empresa_id, servico, origem) WHERE revogado_em IS NULL;
CREATE INDEX plataforma_liberacoes_criado_idx ON plataforma_liberacoes (criado_em DESC);

-- antes do RLS: quem já é cliente continua com tudo
INSERT INTO plataforma_liberacoes (id, empresa_id, servico, origem, motivo)
SELECT gen_random_uuid(), t.id, '*', 'manual', 'Empresa cadastrada antes do catálogo de serviços' FROM tenants t;

-- Quantas vezes, por dia, uma empresa usou um serviço que a liberação não cobre. Sem usuário, caminho ou conteúdo.
CREATE TABLE plataforma_liberacao_observacoes (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  empresa_id   uuid NOT NULL,
  servico      text NOT NULL,
  canal        text NOT NULL CHECK (canal IN ('http', 'mcp', 'job')),
  dia          date NOT NULL,
  contagem     bigint NOT NULL CHECK (contagem > 0),
  primeiro_em  timestamptz NOT NULL,
  ultimo_em    timestamptz NOT NULL,
  UNIQUE (empresa_id, servico, canal, dia)
);
CREATE INDEX plataforma_liberacao_observacoes_dia_idx ON plataforma_liberacao_observacoes (dia);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_liberacoes', 'plataforma_liberacao_observacoes'] LOOP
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
GRANT SELECT, INSERT, UPDATE ON plataforma_liberacoes TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_liberacao_observacoes TO nitrous_sys;
-- o banco também recusa apagar observação dentro dos 90 dias (a mesma condição da rotina de retenção)
CREATE POLICY sys_expurgar ON plataforma_liberacao_observacoes AS RESTRICTIVE FOR DELETE TO nitrous_sys USING (dia < current_date - 90);
-- a função SECURITY DEFINER abaixo lê as liberações como dono
CREATE POLICY ler_liberacoes ON plataforma_liberacoes FOR SELECT TO CURRENT_USER USING (true);

-- O que a liberação precisa saber da própria empresa: situação, cobrança, serviços do contrato ou do plano e liberações em aberto
-- (o vencimento é conferido no código, com o relógio do serviço).
-- +goose StatementBegin
CREATE FUNCTION app_liberacao_empresa() RETURNS TABLE (situacao text, cobranca_status text, todos_servicos boolean, modulos text[], liberacoes jsonb)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.situacao, t.cobranca_status, c.todos_servicos, c.modulos,
         coalesce((SELECT jsonb_agg(jsonb_build_object('servico', l.servico, 'origem', l.origem, 'ate', l.ate))
                   FROM plataforma_liberacoes l WHERE l.empresa_id = t.id AND l.revogado_em IS NULL), '[]'::jsonb)
  FROM tenants t
  CROSS JOIN LATERAL app_contrato_empresa(t.id) c
  WHERE t.id = app_tenant()
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_liberacao_empresa() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_liberacao_empresa() TO nitrous_app, nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_liberacao_empresa();
DROP TABLE plataforma_liberacao_observacoes, plataforma_liberacoes;
