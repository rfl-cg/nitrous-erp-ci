-- REL-01: relatórios agendados por e-mail. Um agendamento guarda o que enviar (relatório fixo, personalizado ou o Painel), os filtros,
-- o formato (PDF, XLSX ou CSV), quando (diário, semanal ou mensal, em horário de Brasília) e quem recebe (usuários da empresa e o
-- contador cadastrado). Cada rodada roda com as permissões de quem agendou; se ele perder o acesso, o agendamento pausa e ele é avisado.
-- `relatorio_execucoes` é o histórico, com as falhas visíveis. A função app_relatorios_agendados_pendentes devolve só os ids das empresas
-- com agendamento na hora: o job usa o papel nitrous_sys apenas para isso e depois trabalha em cada empresa sob RLS (mesmo modelo do
-- resumo diário, 0258).
-- +goose Up
CREATE TABLE relatorio_agendamentos (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome             text NOT NULL CHECK (length(btrim(nome)) BETWEEN 1 AND 80),
  origem           text NOT NULL CHECK (origem IN ('relatorio', 'personalizado', 'painel')),
  relatorio_id     text NOT NULL DEFAULT '',                       -- id do relatório fixo do catálogo
  personalizado_id uuid REFERENCES relatorios_personalizados(id) ON DELETE CASCADE,
  layout_id        uuid REFERENCES painel_layouts(id) ON DELETE CASCADE, -- vazio no painel = o layout padrão de quem agendou
  filtros          jsonb NOT NULL DEFAULT '{}',                    -- filtros salvos do relatório fixo
  periodo          text NOT NULL DEFAULT '' CHECK (periodo IN ('', 'ontem', 'ultimos_7', 'ultimos_30', 'mes_atual', 'mes_anterior', 'ano_atual')),
  colunas          text[] NOT NULL DEFAULT '{}',                   -- vazio = as colunas padrão
  sort             text NOT NULL DEFAULT '',
  ordem            text NOT NULL DEFAULT 'asc' CHECK (ordem IN ('asc', 'desc')),
  formato          text NOT NULL CHECK (formato IN ('pdf', 'xlsx', 'csv')),
  frequencia       text NOT NULL CHECK (frequencia IN ('diario', 'semanal', 'mensal')),
  hora             time NOT NULL,
  dia_semana       smallint CHECK (dia_semana BETWEEN 1 AND 7),    -- 1 = segunda ... 7 = domingo
  dia_mes          smallint CHECK (dia_mes BETWEEN 1 AND 31),      -- mês curto: vai para o último dia
  destinatarios    uuid[] NOT NULL DEFAULT '{}',                   -- usuários da empresa (conferidos no service)
  enviar_contador  boolean NOT NULL DEFAULT false,
  contador_email   text NOT NULL DEFAULT '',                       -- e-mail do contador no dia em que foi agendado: se a configuração mudar, o envio pausa
  criado_por       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  criado_por_nome  text NOT NULL DEFAULT '',
  ativo            boolean NOT NULL DEFAULT true,
  pausado_motivo   text NOT NULL DEFAULT '',
  proxima_em       timestamptz,                                    -- próxima rodada; nula quando pausado
  lease_ate        timestamptz,                                    -- concessão curta: só uma instância roda cada agendamento
  tentativas       smallint NOT NULL DEFAULT 0,                    -- falhas seguidas da rodada atual (3 e espera a próxima data)
  ultima_em        timestamptz,
  ultimo_status    text NOT NULL DEFAULT '',
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  CHECK ((origem = 'relatorio' AND relatorio_id <> '') OR (origem = 'personalizado' AND personalizado_id IS NOT NULL) OR origem = 'painel'),
  CHECK (frequencia <> 'semanal' OR dia_semana IS NOT NULL),
  CHECK (frequencia <> 'mensal' OR dia_mes IS NOT NULL)
);
CREATE INDEX relatorio_agendamentos_pendentes ON relatorio_agendamentos (proxima_em) WHERE ativo;
CREATE INDEX relatorio_agendamentos_dono ON relatorio_agendamentos (tenant_id, criado_por, created_at DESC);
ALTER TABLE relatorio_agendamentos ENABLE ROW LEVEL SECURITY;
ALTER TABLE relatorio_agendamentos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON relatorio_agendamentos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE relatorio_execucoes (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  agendamento_id uuid NOT NULL REFERENCES relatorio_agendamentos(id) ON DELETE CASCADE,
  previsto_em    timestamptz,                                      -- a hora marcada (nula no «enviar agora»)
  iniciado_em    timestamptz NOT NULL DEFAULT now(),
  concluido_em   timestamptz,
  status         text NOT NULL CHECK (status IN ('ok', 'parcial', 'falha', 'pausado', 'perdido')),
  erro           text NOT NULL DEFAULT '',
  formato        text NOT NULL DEFAULT '',
  arquivo        text NOT NULL DEFAULT '',
  bytes          integer NOT NULL DEFAULT 0,
  destinatarios  smallint NOT NULL DEFAULT 0,
  enviados       smallint NOT NULL DEFAULT 0,
  manual         boolean NOT NULL DEFAULT false                    -- «enviar agora», pedido por uma pessoa
);
CREATE INDEX relatorio_execucoes_agendamento ON relatorio_execucoes (tenant_id, agendamento_id, iniciado_em DESC);
ALTER TABLE relatorio_execucoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE relatorio_execucoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON relatorio_execucoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Empresas com agendamento na hora (proxima_em já passou e a concessão acabou).
-- +goose StatementBegin
CREATE FUNCTION app_relatorios_agendados_pendentes(agora timestamptz) RETURNS TABLE (tenant_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT DISTINCT a.tenant_id FROM relatorio_agendamentos a
  WHERE a.ativo AND a.proxima_em IS NOT NULL AND a.proxima_em <= agora AND (a.lease_ate IS NULL OR a.lease_ate <= agora)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_relatorios_agendados_pendentes(timestamptz) FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_sys') THEN
    GRANT EXECUTE ON FUNCTION app_relatorios_agendados_pendentes(timestamptz) TO nitrous_sys;
  END IF;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_relatorios_agendados_pendentes(timestamptz);
DROP TABLE relatorio_execucoes, relatorio_agendamentos;
