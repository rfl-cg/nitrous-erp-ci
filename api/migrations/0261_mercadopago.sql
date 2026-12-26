-- MP-01: Mercado Pago. Estado do OAuth genérico da Central, links de pagamento (Checkout Pro) ligados a contas a receber,
-- pagamentos consultados no provedor (idempotência da baixa) e relatórios de liberações já importados na conciliação.
-- Nenhum dado de cartão é guardado: só ids, valores, situação e o que o Mercado Pago devolve. Plano: docs/modulos/integracoes.md §4.
-- (A faixa 0254–0259 ficou para as outras tarefas em andamento; esta vem depois da 0260, da Central.)
-- +goose Up
CREATE TABLE integracoes_oauth_estados (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  provedor   text NOT NULL,
  ambiente   text NOT NULL DEFAULT 'producao' CHECK (ambiente IN ('producao', 'sandbox')),
  apelido    text NOT NULL DEFAULT '',
  user_id    uuid,
  -- hash (SHA-256) do nonce que foi para o navegador de quem iniciou, num cookie HttpOnly: o retorno só vale no mesmo navegador
  nonce_hash bytea NOT NULL,
  expira_em  timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE integracoes_oauth_estados ENABLE ROW LEVEL SECURITY;
ALTER TABLE integracoes_oauth_estados FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON integracoes_oauth_estados USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON integracoes_oauth_estados TO nitrous_app;

CREATE TABLE mp_cobrancas (
  id                uuid PRIMARY KEY,
  tenant_id         uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id           uuid NOT NULL REFERENCES lojas(id),
  conexao_id        uuid NOT NULL REFERENCES integracoes_conexoes(id),
  lancamento_id     uuid NOT NULL REFERENCES lancamentos(id),
  preference_id     text NOT NULL DEFAULT '',
  init_point        text NOT NULL DEFAULT '',
  valor             numeric(14,2) NOT NULL CHECK (valor > 0),
  descricao         text NOT NULL DEFAULT '',
  situacao          text NOT NULL DEFAULT 'criando' CHECK (situacao IN ('criando', 'ativa', 'paga', 'conferencia', 'expirada', 'cancelada')),
  expira_em         timestamptz NOT NULL,
  pagamento_id      text NOT NULL DEFAULT '',
  valor_pago        numeric(14,2),
  valor_reembolsado numeric(14,2) NOT NULL DEFAULT 0,
  taxa              numeric(14,2),
  pago_em           date,
  baixa_id          uuid,
  mensagem          text NOT NULL DEFAULT '',
  consultado_em     timestamptz,
  created_by        uuid,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mp_cobrancas_lanc ON mp_cobrancas (tenant_id, lancamento_id, created_at DESC);
CREATE INDEX mp_cobrancas_abertas ON mp_cobrancas (tenant_id, conexao_id) WHERE situacao IN ('ativa', 'conferencia');
CREATE UNIQUE INDEX mp_cobrancas_pref_uq ON mp_cobrancas (tenant_id, conexao_id, preference_id) WHERE preference_id <> '';
ALTER TABLE mp_cobrancas ENABLE ROW LEVEL SECURITY;
ALTER TABLE mp_cobrancas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mp_cobrancas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON mp_cobrancas TO nitrous_app;

-- Um pagamento do Mercado Pago por linha: o mesmo aviso (ou o mesmo pagamento visto de novo) nunca baixa duas vezes.
CREATE TABLE mp_pagamentos (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  cobranca_id    uuid NOT NULL REFERENCES mp_cobrancas(id) ON DELETE CASCADE,
  pagamento_id   text NOT NULL,
  status         text NOT NULL,
  status_detalhe text NOT NULL DEFAULT '',
  valor          numeric(14,2) NOT NULL,
  reembolsado    numeric(14,2) NOT NULL DEFAULT 0,
  taxa           numeric(14,2),
  aprovado_em    timestamptz,
  baixa_id       uuid,
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, pagamento_id)
);
CREATE INDEX mp_pagamentos_cob ON mp_pagamentos (tenant_id, cobranca_id);
ALTER TABLE mp_pagamentos ENABLE ROW LEVEL SECURITY;
ALTER TABLE mp_pagamentos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mp_pagamentos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON mp_pagamentos TO nitrous_app;

-- Relatório de liberações já trazido para a conciliação (um arquivo entra uma vez só).
CREATE TABLE mp_relatorios (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conexao_id  uuid NOT NULL REFERENCES integracoes_conexoes(id),
  arquivo     text NOT NULL,
  linhas      int NOT NULL DEFAULT 0,
  novas       int NOT NULL DEFAULT 0,
  extrato_id  uuid,
  importado_em timestamptz NOT NULL DEFAULT now(),
  UNIQUE (conexao_id, arquivo)
);
ALTER TABLE mp_relatorios ENABLE ROW LEVEL SECURITY;
ALTER TABLE mp_relatorios FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mp_relatorios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON mp_relatorios TO nitrous_app;

-- As rotinas de fundo (consulta de links em aberto e repasses do dia) não têm empresa de partida. O papel nitrous_sys não lê
-- as tabelas: só descobre, por esta função, quais empresas têm conexão do Mercado Pago ativa (padrão de app_mkt_trabalho_vencido).
-- +goose StatementBegin
CREATE FUNCTION app_mp_empresas() RETURNS TABLE (o_tenant uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT DISTINCT tenant_id FROM integracoes_conexoes WHERE provedor = 'mp' AND estado IN ('conectada', 'erro')
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_mp_empresas() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_mp_empresas() TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_mp_empresas();
DROP TABLE mp_relatorios;
DROP TABLE mp_pagamentos;
DROP TABLE mp_cobrancas;
DROP TABLE integracoes_oauth_estados;
