-- CON-08 (Google Agenda e Planilhas): o vínculo de UMA pessoa com a conta Google dela. A conexão (tokens cifrados, renovação, estado) é a da Central
-- de integrações (integracoes_conexoes, provedor «google_agenda»); aqui ficam só as escolhas da pessoa e o calendário «Nitrous» que o Nitrous
-- criou na conta dela (escopo calendar.app.created: o Nitrous só enxerga o que ele mesmo criou). Nada de token nesta tabela.
-- +goose Up
CREATE TABLE google_vinculos (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  user_id        uuid NOT NULL REFERENCES users(id),
  conexao_id     uuid NOT NULL REFERENCES integracoes_conexoes(id),
  calendario_id  text NOT NULL DEFAULT '' CHECK (length(calendario_id) <= 300),   -- o calendário «Nitrous» na conta Google; vazio até a primeira sincronização
  enviar_agenda  boolean NOT NULL DEFAULT true,   -- a agenda do Nitrous aparece no Google Agenda
  trazer_ocupado boolean NOT NULL DEFAULT true,   -- o que a pessoa marca no Google volta como «Ocupado» (só o horário)
  estado         text NOT NULL DEFAULT 'ativo' CHECK (estado IN ('ativo', 'reconectar')),
  proxima_em     timestamptz NOT NULL DEFAULT now(),   -- próxima sincronização
  lease_ate      timestamptz,                          -- concessão curta: só uma instância sincroniza cada pessoa por vez
  ultima_sync_em timestamptz,
  ultimo_erro    text NOT NULL DEFAULT '' CHECK (length(ultimo_erro) <= 300),
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, user_id)
);
CREATE INDEX google_vinculos_conexao_idx ON google_vinculos (tenant_id, conexao_id);
ALTER TABLE google_vinculos ENABLE ROW LEVEL SECURITY;
ALTER TABLE google_vinculos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON google_vinculos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Planilhas: um relatório agendado pode, além do e-mail, atualizar uma planilha Google (criada pelo Nitrous na conta de quem agendou).
CREATE TABLE google_planilhas (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  agendamento_id uuid NOT NULL REFERENCES relatorio_agendamentos(id) ON DELETE CASCADE,
  vinculo_id     uuid NOT NULL REFERENCES google_vinculos(id) ON DELETE CASCADE,
  planilha_id    text NOT NULL DEFAULT '' CHECK (length(planilha_id) <= 200),    -- vazio até a primeira entrega
  url            text NOT NULL DEFAULT '' CHECK (length(url) <= 400),
  ultima_em      timestamptz,
  ultimo_erro    text NOT NULL DEFAULT '' CHECK (length(ultimo_erro) <= 300),
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, agendamento_id)
);
CREATE INDEX google_planilhas_vinculo_idx ON google_planilhas (tenant_id, vinculo_id);
ALTER TABLE google_planilhas ENABLE ROW LEVEL SECURITY;
ALTER TABLE google_planilhas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON google_planilhas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- A rotina de sincronização não tem empresa de partida: o papel nitrous_sys só descobre, por esta função, quais empresas têm vínculo ativo
-- (nunca lê o vínculo; padrão de app_stone_empresas).
-- +goose StatementBegin
CREATE FUNCTION app_google_empresas() RETURNS TABLE (o_tenant uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT DISTINCT tenant_id FROM google_vinculos WHERE estado = 'ativo'
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_google_empresas() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_google_empresas() TO nitrous_sys;

-- +goose Down
DROP FUNCTION app_google_empresas();
DROP TABLE google_planilhas;
DROP TABLE google_vinculos;
