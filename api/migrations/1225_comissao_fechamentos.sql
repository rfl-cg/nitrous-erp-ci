-- COMIS-01: fechamento e pagamento de comissões. O relatório de comissões (V-06) calcula; o fechamento congela o resultado de um período
-- para um vendedor, gera UMA conta a pagar (Financeiro) e marca cada venda como comissionada naquele fechamento.
-- `comissao_fechamentos`: um por vendedor e período. `total` é o valor da conta a pagar (vendas menos estornos de devolução);
-- `estornos` é a parte abatida por devoluções (positiva). Desfazer só vale enquanto a conta a pagar não tiver baixa: o lançamento é
-- cancelado pelo caminho normal e nada é apagado (`desfeito_em`).
-- `comissao_fechamento_itens`: as vendas e os estornos de devolução que entraram. Venda de comissão «integral» já fechada não entra de novo
-- (índice único parcial enquanto o fechamento não foi desfeito); na liberação «ao receber» a mesma venda volta a cada recebimento, e o
-- que impede a repetição é o período (o service recusa períodos que se sobrepõem para o mesmo vendedor). Devolução tardia não está
-- no período já fechado: entra como estorno (valor negativo) no fechamento seguinte.
-- Vendas de comissão «integral» não têm trava de período (a venda lançada tarde num período fechado entra no próximo fechamento);
-- as de «ao receber» recusam período que se sobrepõe a fechamento ou saldo ativo do mesmo vendedor (service).
-- +goose Up
CREATE TABLE comissao_fechamentos (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  vendedor_id    uuid NOT NULL REFERENCES funcionarios(id),
  periodo_de     date NOT NULL,
  periodo_ate    date NOT NULL,
  bruto          numeric(14,2) NOT NULL DEFAULT 0,
  estornos       numeric(14,2) NOT NULL DEFAULT 0,
  saldo_anterior numeric(14,2) NOT NULL DEFAULT 0,
  total          numeric(14,2) NOT NULL CHECK (total > 0),
  lancamento_id  uuid NOT NULL REFERENCES lancamentos(id),
  fechado_por    text NOT NULL DEFAULT '',
  fechado_em     timestamptz NOT NULL DEFAULT now(),
  desfeito_por   text,
  desfeito_em    timestamptz,
  CHECK (periodo_ate >= periodo_de)
);
CREATE INDEX comissao_fechamentos_lista ON comissao_fechamentos (tenant_id, vendedor_id, periodo_ate DESC);
ALTER TABLE comissao_fechamentos ENABLE ROW LEVEL SECURITY;
ALTER TABLE comissao_fechamentos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON comissao_fechamentos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- `comissao_saldos`: o «saldo a descontar». Quando o período de um vendedor termina negativo (estornos de devolução maiores que a
-- comissão), nada vira conta a pagar: o valor fica aqui, com as vendas e os estornos do período, e é consumido (descontado) no
-- próximo fechamento do vendedor (`consumido_fechamento_id`). Desfazer esse fechamento devolve o saldo.
-- Um saldo novo pode absorver o anterior (`substituido_por`): o saldo ativo é o que não foi consumido nem substituído.
CREATE TABLE comissao_saldos (
  id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id               uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  vendedor_id             uuid NOT NULL REFERENCES funcionarios(id),
  periodo_de              date NOT NULL,
  periodo_ate             date NOT NULL,
  valor                   numeric(14,2) NOT NULL CHECK (valor >= 0),
  gerado_por              text NOT NULL DEFAULT '',
  gerado_em               timestamptz NOT NULL DEFAULT now(),
  consumido_fechamento_id uuid REFERENCES comissao_fechamentos(id),
  substituido_por         uuid REFERENCES comissao_saldos(id),
  CHECK (periodo_ate >= periodo_de)
);
CREATE INDEX comissao_saldos_abertos ON comissao_saldos (tenant_id, vendedor_id) WHERE consumido_fechamento_id IS NULL AND substituido_por IS NULL;
ALTER TABLE comissao_saldos ENABLE ROW LEVEL SECURITY;
ALTER TABLE comissao_saldos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON comissao_saldos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE comissao_fechamento_itens (
  id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id               uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  fechamento_id           uuid REFERENCES comissao_fechamentos(id),
  saldo_id                uuid REFERENCES comissao_saldos(id),
  pedido_id               uuid NOT NULL REFERENCES pedidos(id),
  estorno_de_devolucao_id uuid REFERENCES devolucoes(id),
  liberacao               text NOT NULL CHECK (liberacao IN ('integral','parcial')),
  valor                   numeric(14,2) NOT NULL,
  desfeito_em             timestamptz,
  CHECK ((fechamento_id IS NULL) <> (saldo_id IS NULL))
);
CREATE UNIQUE INDEX comissao_itens_venda_uq ON comissao_fechamento_itens (tenant_id, pedido_id)
  WHERE desfeito_em IS NULL AND estorno_de_devolucao_id IS NULL AND liberacao = 'integral';
CREATE UNIQUE INDEX comissao_itens_estorno_uq ON comissao_fechamento_itens (tenant_id, estorno_de_devolucao_id)
  WHERE desfeito_em IS NULL AND estorno_de_devolucao_id IS NOT NULL;
CREATE INDEX comissao_itens_fechamento ON comissao_fechamento_itens (tenant_id, fechamento_id) WHERE fechamento_id IS NOT NULL;
CREATE INDEX comissao_itens_saldo ON comissao_fechamento_itens (tenant_id, saldo_id) WHERE saldo_id IS NOT NULL;
CREATE INDEX comissao_itens_pedido ON comissao_fechamento_itens (tenant_id, pedido_id) WHERE desfeito_em IS NULL;
ALTER TABLE comissao_fechamento_itens ENABLE ROW LEVEL SECURITY;
ALTER TABLE comissao_fechamento_itens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON comissao_fechamento_itens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE comissao_fechamento_itens;
DROP TABLE comissao_saldos;
DROP TABLE comissao_fechamentos;
