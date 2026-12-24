-- +goose Up
-- CRM de campo, fase 2 (vender mais): metas do vendedor além do valor (positivação, mix de linhas, clientes novos) e os bônus
-- que entram na comissão prevista. A meta de valor continua em metas_venda (LX-01); aqui só o que é do CRM de campo.
-- Uma linha por vendedor e mês. Sem linha = o gestor ainda não definiu (o ranking usa só o valor).
CREATE TABLE metas_campo (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  vendedor_id     uuid NOT NULL REFERENCES funcionarios(id),
  mes             date NOT NULL CHECK (mes = date_trunc('month', mes)::date),
  positivacao_pct smallint CHECK (positivacao_pct BETWEEN 1 AND 100), -- % da carteira que precisa comprar no mês
  mix_linhas      smallint CHECK (mix_linhas BETWEEN 1 AND 200),      -- grupos de produtos diferentes vendidos no mês
  clientes_novos  smallint CHECK (clientes_novos BETWEEN 0 AND 1000), -- clientes cadastrados na carteira no mês
  bonus_mix       numeric(14,2) NOT NULL DEFAULT 0 CHECK (bonus_mix >= 0),   -- somado à comissão ao bater o mix
  bonus_meta      numeric(14,2) NOT NULL DEFAULT 0 CHECK (bonus_meta >= 0),  -- somado à comissão ao bater valor e positivação
  updated_by      uuid,
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, vendedor_id, mes)
);
CREATE INDEX metas_campo_mes_idx ON metas_campo (tenant_id, mes);

ALTER TABLE metas_campo ENABLE ROW LEVEL SECURITY;
ALTER TABLE metas_campo FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON metas_campo USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- a sugestão de pedido e o mix leem os itens vendidos por cliente e por vendedor
CREATE INDEX IF NOT EXISTS pedidos_vendedor_venda_idx ON pedidos (tenant_id, vendedor_id, data_venda) WHERE etapa = 'venda' AND deleted_at IS NULL;

SELECT app_fk_tenant();

-- +goose Down
DROP INDEX IF EXISTS pedidos_vendedor_venda_idx;
DROP TABLE metas_campo;
