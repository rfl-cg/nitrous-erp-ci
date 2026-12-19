-- OE-17: régua de cobrança. Multa e juros de atraso por loja (sugeridos na baixa de conta a receber), passos de lembrete
-- por dias de vencimento (D-3, D+1, D+7…) que a rotina diária da W-01b publica como evento, opt-out por cliente e o
-- histórico do que foi enviado (ou deixou de ser, e por quê) em cada lançamento. Tudo desligado por padrão.

-- +goose Up
CREATE TABLE cobranca_lojas (
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  loja_id        uuid NOT NULL REFERENCES lojas(id),
  encargos_ativo boolean NOT NULL DEFAULT false,                                          -- sugere multa e juros na baixa
  multa_pct      numeric(5,2) NOT NULL DEFAULT 0 CHECK (multa_pct BETWEEN 0 AND 20),      -- % uma vez sobre o valor em atraso
  juros_mes_pct  numeric(5,2) NOT NULL DEFAULT 0 CHECK (juros_mes_pct BETWEEN 0 AND 30),  -- % ao mês, pro rata die (dia = 1/30)
  carencia_dias  integer NOT NULL DEFAULT 0 CHECK (carencia_dias BETWEEN 0 AND 60),       -- até quantos dias de atraso não cobra
  juros_teto_pct numeric(6,2) NOT NULL DEFAULT 100 CHECK (juros_teto_pct BETWEEN 0 AND 1000), -- juros acumulados nunca passam disto % do valor
  regua_ativa    boolean NOT NULL DEFAULT false,                                          -- envia os lembretes da régua desta loja
  atualizado_em  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, loja_id)
);

CREATE TABLE cobranca_passos (
  id         uuid PRIMARY KEY,
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  dias       integer NOT NULL CHECK (dias BETWEEN -60 AND 365),                          -- relativo ao vencimento: -3 = 3 dias antes; 7 = 7 dias depois
  assunto    text NOT NULL CHECK (length(assunto) BETWEEN 1 AND 200),
  mensagem   text NOT NULL CHECK (length(mensagem) BETWEEN 1 AND 4000),
  ativo      boolean NOT NULL DEFAULT true,
  UNIQUE (tenant_id, dias)
);

-- Cliente que pediu para não receber cobrança automática.
CREATE TABLE cobranca_optout (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  pessoa_id  uuid NOT NULL REFERENCES pessoas(id),
  motivo     text NOT NULL DEFAULT '' CHECK (length(motivo) <= 300),
  por        text NOT NULL DEFAULT '',
  desde      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, pessoa_id)
);

-- Histórico por lançamento. Só entram desfechos finais: enviado (e-mail ou contato manual) ou ignorado, com o motivo.
-- Falha de envio não grava nada (o despachante tenta de novo). O índice único garante um e-mail por conta, vencimento e passo.
CREATE TABLE cobranca_envios (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  lancamento_id uuid NOT NULL REFERENCES lancamentos(id),
  loja_id      uuid REFERENCES lojas(id),
  pessoa_id    uuid REFERENCES pessoas(id),
  passo_dias   integer,
  vencimento   date NOT NULL,
  canal        text NOT NULL CHECK (canal IN ('email', 'whatsapp_manual', 'manual')),
  status       text NOT NULL CHECK (status IN ('enviado', 'ignorado')),
  motivo       text NOT NULL DEFAULT '',
  destinatario text NOT NULL DEFAULT '',
  assunto      text NOT NULL DEFAULT '',
  evento_id    uuid,
  ator_nome    text NOT NULL DEFAULT '',
  criado_em    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX cobranca_envios_passo_uq ON cobranca_envios (tenant_id, lancamento_id, vencimento, passo_dias) WHERE canal = 'email';
CREATE INDEX cobranca_envios_lanc ON cobranca_envios (tenant_id, lancamento_id, criado_em DESC);

ALTER TABLE cobranca_lojas ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cobranca_lojas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE cobranca_passos ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cobranca_passos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE cobranca_optout ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cobranca_optout USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE cobranca_envios ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cobranca_envios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON cobranca_lojas, cobranca_passos, cobranca_optout, cobranca_envios TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE cobranca_envios, cobranca_optout, cobranca_passos, cobranca_lojas;
