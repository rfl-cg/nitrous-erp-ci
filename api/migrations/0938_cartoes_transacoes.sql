-- CON-01: a venda no cartão (NSU), as parcelas (bruto, taxa, líquido, previsão, pagamento, antecipação) e os eventos
-- (cancelamento, chargeback). A mesma venda chega em arquivos de dias diferentes: a chave (adquirente + NSU) junta as partes.
-- +goose Up
CREATE TABLE cartao_transacoes (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id       uuid NOT NULL REFERENCES lojas(id),
  adquirente    text NOT NULL,
  chave         text NOT NULL,
  ref_externa   text NOT NULL DEFAULT '',
  capturada_em  timestamptz,
  metodo        text NOT NULL DEFAULT '' CHECK (metodo IN ('', 'credito', 'debito', 'voucher', 'pix', 'boleto', 'outro')),
  bandeira      text NOT NULL DEFAULT '',
  autorizacao   text NOT NULL DEFAULT '',
  cartao        text NOT NULL DEFAULT '',
  terminal      text NOT NULL DEFAULT '',
  num_parcelas  int NOT NULL DEFAULT 1 CHECK (num_parcelas >= 1),
  valor_bruto   numeric(14,2) NOT NULL DEFAULT 0,
  valor_cancelado numeric(14,2) NOT NULL DEFAULT 0,
  capturada     boolean NOT NULL DEFAULT false,
  situacao      text NOT NULL DEFAULT 'capturada' CHECK (situacao IN ('capturada', 'cancelada', 'cancelada_parcial', 'chargeback')),
  arquivo_id    uuid REFERENCES cartao_arquivos(id) ON DELETE SET NULL,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, adquirente, chave)
);
CREATE INDEX cartao_transacoes_loja ON cartao_transacoes (tenant_id, loja_id, capturada_em DESC);
CREATE INDEX cartao_transacoes_aut ON cartao_transacoes (tenant_id, autorizacao) WHERE autorizacao <> '';
CREATE INDEX cartao_transacoes_ref ON cartao_transacoes (tenant_id, ref_externa) WHERE ref_externa <> '';
ALTER TABLE cartao_transacoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE cartao_transacoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cartao_transacoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON cartao_transacoes TO nitrous_app;

CREATE TABLE cartao_parcelas (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  transacao_id     uuid NOT NULL REFERENCES cartao_transacoes(id) ON DELETE CASCADE,
  numero           int NOT NULL CHECK (numero >= 1),
  valor_bruto      numeric(14,2) NOT NULL,
  valor_liquido    numeric(14,2) NOT NULL,
  taxa_mdr         numeric(14,2) NOT NULL DEFAULT 0,
  taxa_antecipacao numeric(14,2) NOT NULL DEFAULT 0,
  taxa_unica       boolean NOT NULL DEFAULT false,
  previsao         date,
  pago_em          date,
  original_em      date,
  antecipada       boolean NOT NULL DEFAULT false,
  pagamento_chave  text NOT NULL DEFAULT '',
  situacao         text NOT NULL DEFAULT 'prevista' CHECK (situacao IN ('prevista', 'paga', 'cancelada', 'chargeback')),
  -- casamento com a conta a receber de cartão
  lancamento_id    uuid REFERENCES lancamentos(id),
  casamento        text NOT NULL DEFAULT '' CHECK (casamento IN ('', 'nsu', 'autorizacao', 'valor_data', 'manual')),
  casado_em        timestamptz,
  -- taxa conferida com a esperada (forma de pagamento ou configuração)
  taxa_pct         numeric(9,4),
  taxa_esperada_pct numeric(9,4),
  divergente       boolean NOT NULL DEFAULT false,
  -- mudança depois do pagamento (valores ou chargeback): fica marcada para a pessoa conferir; vazio = nada a rever
  revisao          text NOT NULL DEFAULT '',
  -- baixa do lançamento feita pela conciliação (com a taxa lançada como despesa)
  baixa_id         uuid REFERENCES lancamento_baixas(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, transacao_id, numero)
);
CREATE INDEX cartao_parcelas_transacao ON cartao_parcelas (tenant_id, transacao_id);
CREATE INDEX cartao_parcelas_sem_lanc ON cartao_parcelas (tenant_id, previsao) WHERE lancamento_id IS NULL AND situacao <> 'cancelada';
CREATE INDEX cartao_parcelas_lanc ON cartao_parcelas (tenant_id, lancamento_id) WHERE lancamento_id IS NOT NULL;
CREATE INDEX cartao_parcelas_pagamento ON cartao_parcelas (tenant_id, pagamento_chave) WHERE pagamento_chave <> '';
CREATE INDEX cartao_parcelas_divergentes ON cartao_parcelas (tenant_id) WHERE divergente;
-- um lançamento é de uma parcela só
CREATE UNIQUE INDEX cartao_parcelas_lanc_uq ON cartao_parcelas (tenant_id, lancamento_id) WHERE lancamento_id IS NOT NULL;
ALTER TABLE cartao_parcelas ENABLE ROW LEVEL SECURITY;
ALTER TABLE cartao_parcelas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cartao_parcelas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON cartao_parcelas TO nitrous_app;

CREATE TABLE cartao_eventos (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  transacao_id  uuid NOT NULL REFERENCES cartao_transacoes(id) ON DELETE CASCADE,
  tipo          text NOT NULL CHECK (tipo IN ('cancelamento', 'chargeback', 'chargeback_reembolso')),
  chave         text NOT NULL,
  parcela       int NOT NULL DEFAULT 0,
  valor         numeric(14,2) NOT NULL,
  cobrado       numeric(14,2) NOT NULL DEFAULT 0,
  data          date,
  cobranca_em   date,
  motivo        text NOT NULL DEFAULT '',
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, transacao_id, tipo, chave)
);
CREATE INDEX cartao_eventos_transacao ON cartao_eventos (tenant_id, transacao_id);
ALTER TABLE cartao_eventos ENABLE ROW LEVEL SECURITY;
ALTER TABLE cartao_eventos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cartao_eventos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON cartao_eventos TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE cartao_eventos;
DROP TABLE cartao_parcelas;
DROP TABLE cartao_transacoes;
