-- CON-01: conciliação de cartões (Stone primeiro; Cielo, Rede, PagSeguro e Getnet entram como adaptadores da mesma tabela).
-- Configuração por loja e adquirente, e o registro de cada arquivo importado (o mesmo arquivo nunca entra duas vezes).
-- Faixa 0750–0753 (a 0600+ é das permissões v2). Plano: docs/modulos/integracoes.md (CON-01).
-- +goose Up
CREATE TABLE cartao_config (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id          uuid NOT NULL REFERENCES lojas(id),
  adquirente       text NOT NULL CHECK (adquirente ~ '^[a-z0-9_]{2,20}$'),
  -- conta bancária onde a adquirente deposita (as linhas do extrato dessa conta casam com os pagamentos)
  conta_bancaria_id uuid REFERENCES contas_bancarias(id),
  -- conta do plano onde a taxa (MDR e antecipação) é lançada como despesa na baixa
  plano_taxa_id    uuid REFERENCES plano_contas(id),
  -- casamento da parcela da adquirente com a conta a receber de cartão
  tolerancia_dias  int NOT NULL DEFAULT 3 CHECK (tolerancia_dias BETWEEN 0 AND 30),
  tolerancia_valor numeric(14,2) NOT NULL DEFAULT 0.05 CHECK (tolerancia_valor >= 0 AND tolerancia_valor <= 50),
  -- taxa (MDR) esperada quando a forma de pagamento não tem a sua; tolerância em pontos percentuais
  mdr_credito      numeric(7,4) NOT NULL DEFAULT 0 CHECK (mdr_credito >= 0 AND mdr_credito < 100),
  mdr_debito       numeric(7,4) NOT NULL DEFAULT 0 CHECK (mdr_debito >= 0 AND mdr_debito < 100),
  tolerancia_taxa  numeric(7,4) NOT NULL DEFAULT 0.10 CHECK (tolerancia_taxa >= 0 AND tolerancia_taxa < 100),
  -- StoneCode (código do estabelecimento) desta loja: liga a loja à conexão da Central (ext_conta_id) e nunca importa o arquivo de uma loja em outra
  codigo           text NOT NULL DEFAULT '' CHECK (codigo ~ '^[0-9]{0,20}$'),
  -- sincronização pela API (Central de integrações): último dia importado
  sync_ate         date,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, loja_id, adquirente)
);
CREATE UNIQUE INDEX cartao_config_codigo_uq ON cartao_config (tenant_id, adquirente, codigo) WHERE codigo <> '';
ALTER TABLE cartao_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE cartao_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cartao_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON cartao_config TO nitrous_app;

CREATE TABLE cartao_arquivos (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id         uuid NOT NULL REFERENCES lojas(id),
  adquirente      text NOT NULL,
  nome            text NOT NULL DEFAULT '',
  hash            text NOT NULL,
  origem          text NOT NULL CHECK (origem IN ('arquivo', 'api')),
  codigo          text NOT NULL DEFAULT '',
  data_referencia date,
  transacoes      int NOT NULL DEFAULT 0,
  parcelas        int NOT NULL DEFAULT 0,
  pagamentos      int NOT NULL DEFAULT 0,
  novas           int NOT NULL DEFAULT 0,
  atualizadas     int NOT NULL DEFAULT 0,
  importado_por   text NOT NULL DEFAULT '',
  created_by      uuid,
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, loja_id, adquirente, hash)
);
CREATE INDEX cartao_arquivos_recentes ON cartao_arquivos (tenant_id, loja_id, created_at DESC);
ALTER TABLE cartao_arquivos ENABLE ROW LEVEL SECURITY;
ALTER TABLE cartao_arquivos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cartao_arquivos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON cartao_arquivos TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE cartao_arquivos;
DROP TABLE cartao_config;
