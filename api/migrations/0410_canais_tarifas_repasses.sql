-- CV-11: tarifas por pedido, repasses e conciliação dos canais de venda. docs/modulos/canais-venda.md §3.10.
-- O pedido do canal ganha de onde vieram as tarifas e os ids dos pagamentos (o Mercado Livre paga pelo Mercado Pago: o relatório de
-- liberações cita o pagamento). Cada pedido tem UM repasse (mkt_repasses): «previsto» pelo líquido do pedido, e «recebido» ou
-- «divergente» quando o dinheiro aparece (relatório de liberações do Mercado Pago, ou o detalhe de pagamento da Shopee). As linhas do
-- relatório (mkt_repasse_linhas) são únicas por chave: importar o mesmo relatório de novo não duplica nada. A conta do plano das
-- tarifas e a conta bancária dos repasses ficam na conta do canal.
-- +goose Up
ALTER TABLE mkt_contas
  ADD COLUMN plano_tarifa_id     uuid REFERENCES plano_contas(id),
  ADD COLUMN centro_tarifa_id    uuid REFERENCES centros_custo(id),
  ADD COLUMN conta_bancaria_id   uuid REFERENCES contas_bancarias(id);

ALTER TABLE mkt_pedidos
  ADD COLUMN pagamento_ids  text[] NOT NULL DEFAULT '{}',
  ADD COLUMN tarifas_fonte  text NOT NULL DEFAULT 'pedido' CHECK (tarifas_fonte IN ('pedido', 'pagamento'));
CREATE INDEX mkt_pedidos_pagamentos ON mkt_pedidos USING gin (pagamento_ids);

CREATE TABLE mkt_repasses (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id         uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  pedido_canal_id  uuid NOT NULL REFERENCES mkt_pedidos(id) ON DELETE CASCADE,
  origem           text NOT NULL DEFAULT 'previsto' CHECK (origem IN ('previsto', 'relatorio_mp', 'shopee')),
  estado           text NOT NULL DEFAULT 'previsto' CHECK (estado IN ('previsto', 'recebido', 'divergente')),
  bruto            numeric(14,2) NOT NULL DEFAULT 0,   -- o que o comprador pagou (mercadorias mais frete): a conta a receber da venda
  tarifas          numeric(14,2) NOT NULL DEFAULT 0,   -- comissão, tarifa fixa e frete do vendedor do pedido
  esperado         numeric(14,2) NOT NULL DEFAULT 0,   -- líquido que o pedido promete
  recebido         numeric(14,2),                      -- líquido que o canal liberou; vazio enquanto não liberou
  taxa_pagamento   numeric(14,2) NOT NULL DEFAULT 0,   -- taxa do meio de pagamento que o relatório informa
  diferenca        numeric(14,2) NOT NULL DEFAULT 0,   -- recebido menos esperado
  liberado_em      date,
  arquivo          text NOT NULL DEFAULT '',
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (pedido_canal_id)
);
CREATE INDEX mkt_repasses_lista ON mkt_repasses (tenant_id, conta_id, estado, liberado_em DESC NULLS LAST);
ALTER TABLE mkt_repasses ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_repasses FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_repasses USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Cada liberação do relatório (ou do detalhe de pagamento) que cabe num repasse. A chave é a mesma da linha do extrato da conciliação
-- (mp:<pagamento>:<tipo>:<data>:<valor>): a linha do relatório é única, e o repasse soma as que são dele.
CREATE TABLE mkt_repasse_linhas (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  repasse_id    uuid NOT NULL REFERENCES mkt_repasses(id) ON DELETE CASCADE,
  chave         text NOT NULL,
  data          date NOT NULL,
  tipo          text NOT NULL DEFAULT '',
  pagamento_id  text NOT NULL DEFAULT '',
  valor         numeric(14,2) NOT NULL,
  bruto         numeric(14,2) NOT NULL DEFAULT 0,
  taxa          numeric(14,2) NOT NULL DEFAULT 0,
  extrato_linha_id uuid REFERENCES extrato_linhas(id) ON DELETE SET NULL,
  UNIQUE (tenant_id, chave)
);
CREATE INDEX mkt_repasse_linhas_repasse ON mkt_repasse_linhas (tenant_id, repasse_id);
ALTER TABLE mkt_repasse_linhas ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_repasse_linhas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_repasse_linhas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Relatórios de liberações enviados pela tela (um arquivo, uma conta bancária, um registro): o mesmo arquivo de novo só mostra o que
-- já foi feito.
CREATE TABLE mkt_repasse_arquivos (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_bancaria_id uuid NOT NULL REFERENCES contas_bancarias(id),
  nome              text NOT NULL,
  sha256            text NOT NULL,
  linhas            int NOT NULL DEFAULT 0,
  casadas           int NOT NULL DEFAULT 0,
  sem_pedido        int NOT NULL DEFAULT 0,
  novas             int NOT NULL DEFAULT 0,
  extrato_id        uuid,
  importado_por     text NOT NULL DEFAULT '',
  importado_em      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, conta_bancaria_id, sha256)
);
ALTER TABLE mkt_repasse_arquivos ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_repasse_arquivos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_repasse_arquivos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mkt_repasse_arquivos;
DROP TABLE mkt_repasse_linhas;
DROP TABLE mkt_repasses;
DROP INDEX mkt_pedidos_pagamentos;
ALTER TABLE mkt_pedidos DROP COLUMN tarifas_fonte, DROP COLUMN pagamento_ids;
ALTER TABLE mkt_contas DROP COLUMN conta_bancaria_id, DROP COLUMN centro_tarifa_id, DROP COLUMN plano_tarifa_id;
