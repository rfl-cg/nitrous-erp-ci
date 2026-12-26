-- LX-07: configuração das entregas. O caixa de cada entregador (a conta que recebe o dinheiro e o Pix da porta) e a situação em
-- que a venda fica quando é entregue (as automações da situação rodam como em qualquer troca).
-- +goose Up
CREATE TABLE entrega_config (
  tenant_id          uuid PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  situacao_entregue_id uuid REFERENCES situacoes_pedido(id),
  updated_at         timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE entrega_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE entrega_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON entrega_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE entrega_entregadores (
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  funcionario_id uuid NOT NULL REFERENCES funcionarios(id) ON DELETE CASCADE,
  conta_id       uuid NOT NULL REFERENCES contas_bancarias(id),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (funcionario_id)
);
ALTER TABLE entrega_entregadores ENABLE ROW LEVEL SECURITY;
ALTER TABLE entrega_entregadores FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON entrega_entregadores USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE entrega_entregadores;
DROP TABLE entrega_config;
