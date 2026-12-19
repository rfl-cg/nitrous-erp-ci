-- IA-00: teto diário de gasto com IA por empresa, compartilhado entre o Assistente, a voz, o resumo diário e o monitor de preços (LX-09).
-- Generaliza o padrão do LX-09 (teto em micro-dólares, reserva antes de chamar a IA, soma do dia): `ia_gastos` é o razão (um lançamento por chamada,
-- 'reservado' enquanto a chamada corre e 'liquidado' com o custo real depois); `ia_config` guarda o teto e a reserva do resumo; `ia_precos` (global)
-- guarda o preço por modelo, para atualizar sem deploy. O dia é o de São Paulo.
-- +goose Up
CREATE TABLE ia_config (
  tenant_id             uuid PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  ia_ligada             boolean NOT NULL DEFAULT true,
  teto_diario_microusd  bigint NOT NULL DEFAULT 1000000 CHECK (teto_diario_microusd >= 0 AND teto_diario_microusd <= 100000000),
  reserva_resumo_microusd bigint NOT NULL DEFAULT 50000 CHECK (reserva_resumo_microusd >= 0),
  atualizado_em         timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE ia_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE ia_gastos (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  dia                date NOT NULL,
  usuario_id         uuid REFERENCES users(id),
  origem             text NOT NULL CHECK (origem IN ('assistente', 'voz', 'resumo', 'monitor')),
  estado             text NOT NULL DEFAULT 'reservado' CHECK (estado IN ('reservado', 'liquidado')),
  provedor           text NOT NULL DEFAULT '',
  modelo             text NOT NULL DEFAULT '',
  tokens_entrada     integer NOT NULL DEFAULT 0,
  tokens_cache       integer NOT NULL DEFAULT 0,
  tokens_saida       integer NOT NULL DEFAULT 0,
  segundos_audio     integer NOT NULL DEFAULT 0,
  custo_microusd     bigint NOT NULL CHECK (custo_microusd >= 0), -- reservado: a estimativa do pior caso; liquidado: o custo real
  created_at         timestamptz NOT NULL DEFAULT now(),
  liquidado_em       timestamptz
);
CREATE INDEX ia_gastos_dia ON ia_gastos (tenant_id, dia);
ALTER TABLE ia_gastos ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_gastos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_gastos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Preço por modelo, em micro-dólares por 1 milhão de tokens (global: sem tenant_id; a aplicação só lê).
CREATE TABLE ia_precos (
  modelo                  text PRIMARY KEY,
  entrada_microusd_mtok   bigint NOT NULL,
  cache_microusd_mtok     bigint NOT NULL,
  saida_microusd_mtok     bigint NOT NULL,
  atualizado_em           timestamptz NOT NULL DEFAULT now()
);
-- Preços de pico da DeepSeek (o dobro do fora de pico): a estimativa nunca fica abaixo do real.
INSERT INTO ia_precos (modelo, entrada_microusd_mtok, cache_microusd_mtok, saida_microusd_mtok) VALUES
  ('deepseek-flash', 300000, 6000, 1200000),
  ('deepseek-chat', 300000, 6000, 1200000),
  ('deepseek-v4-pro', 1320000, 26400, 3960000);
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE INSERT, UPDATE, DELETE ON ia_precos FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE ia_precos, ia_gastos, ia_config;
