-- CD-41: tetos e desligamentos de IA do dono do produto. Tabela da PLATAFORMA (sem tenant_id): uma linha geral (empresa_id vazio:
-- teto mensal de todas as empresas, «parar toda a IA» e funções paradas) e uma linha por empresa com teto diário próprio do sistema.
-- Sem linha nenhuma nada é limitado nem desligado (o comportamento de sempre). A configuração da empresa (ia_config) nunca é escrita.
-- O razão (iagasto.Reservar) lê só pela função app_ia_plataforma(), que devolve o que vale para a empresa da transação.
-- +goose Up
-- a sugestão de permissões por cargo passa a entrar no razão, para a parada e os tetos do console a alcançarem
ALTER TABLE ia_gastos DROP CONSTRAINT ia_gastos_origem_check;
ALTER TABLE ia_gastos ADD CONSTRAINT ia_gastos_origem_check CHECK (origem IN ('assistente', 'voz', 'resumo', 'monitor', 'fachada', 'atendimento', 'ler_pedido', 'permissoes'));

CREATE TABLE plataforma_ia_limites (
  empresa_id           uuid REFERENCES tenants(id) ON DELETE CASCADE,
  teto_mensal_microusd bigint CHECK (teto_mensal_microusd IS NULL OR teto_mensal_microusd >= 0),
  teto_diario_microusd bigint CHECK (teto_diario_microusd IS NULL OR teto_diario_microusd >= 0),
  parada_total         boolean NOT NULL DEFAULT false,
  funcoes_paradas      text[] NOT NULL DEFAULT '{}',
  versao               integer NOT NULL DEFAULT 1,
  atualizado_em        timestamptz NOT NULL DEFAULT now(),
  UNIQUE NULLS NOT DISTINCT (empresa_id),
  CHECK ((empresa_id IS NULL AND teto_diario_microusd IS NULL)
      OR (empresa_id IS NOT NULL AND teto_mensal_microusd IS NULL AND NOT parada_total AND funcoes_paradas = '{}'))
);
ALTER TABLE plataforma_ia_limites ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_ia_limites FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_ia_limites FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_ia_limites FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE ON plataforma_ia_limites TO nitrous_sys;

-- O que vale para a empresa da transação no dia p_dia (dia de São Paulo). A soma do mês de TODAS as empresas (liquidado mais as
-- reservas ainda correndo, como em iagasto.gasto) só é calculada quando existe teto geral: sem teto, nenhuma consulta de agregação.
-- +goose StatementBegin
CREATE FUNCTION app_ia_plataforma(p_dia date) RETURNS TABLE (parada_total boolean, funcoes_paradas text[], teto_diario_microusd bigint, teto_mensal_microusd bigint, gasto_mes_microusd bigint)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT coalesce(g.parada_total, false), coalesce(g.funcoes_paradas, '{}'), e.teto_diario_microusd, g.teto_mensal_microusd,
    CASE WHEN g.teto_mensal_microusd IS NOT NULL THEN (
      SELECT coalesce(sum(x.custo_microusd), 0)::bigint FROM (
        SELECT t.custo_microusd FROM ia_gastos_totais t WHERE t.dimensao = 'empresa' AND t.chave = ''
          AND t.dia >= date_trunc('month', p_dia)::date AND t.dia < (date_trunc('month', p_dia) + interval '1 month')::date
        UNION ALL
        SELECT r.custo_microusd FROM ia_gastos r WHERE r.estado = 'reservado' AND r.created_at > now() - interval '10 minutes'
          AND r.dia >= date_trunc('month', p_dia)::date AND r.dia < (date_trunc('month', p_dia) + interval '1 month')::date
      ) x) END
  FROM (SELECT 1) um
  LEFT JOIN plataforma_ia_limites g ON g.empresa_id IS NULL
  LEFT JOIN plataforma_ia_limites e ON e.empresa_id = app_tenant()
$$;
-- +goose StatementEnd

-- «Respostas aprovadas» no console: só contagens de avaliações, sem texto e sem pessoa.
-- +goose StatementBegin
CREATE FUNCTION app_console_ia_feedback(p_desde timestamptz) RETURNS TABLE (positivas bigint, avaliadas bigint)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT count(*) FILTER (WHERE voto = 1), count(*) FROM ia_feedback WHERE atualizado_em >= p_desde
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_ia_plataforma(date), app_console_ia_feedback(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_ia_feedback(timestamptz) TO nitrous_sys;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_ia_limites FROM nitrous_app;
    GRANT EXECUTE ON FUNCTION app_ia_plataforma(date) TO nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION app_ia_plataforma(date), app_console_ia_feedback(timestamptz);
DROP TABLE plataforma_ia_limites;
DELETE FROM ia_gastos WHERE origem = 'permissoes';
ALTER TABLE ia_gastos DROP CONSTRAINT ia_gastos_origem_check;
ALTER TABLE ia_gastos ADD CONSTRAINT ia_gastos_origem_check CHECK (origem IN ('assistente', 'voz', 'resumo', 'monitor', 'fachada', 'atendimento', 'ler_pedido'));
