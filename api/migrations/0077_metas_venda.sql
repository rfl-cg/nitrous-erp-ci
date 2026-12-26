-- +goose Up
-- LX-01 (com D-10 e OE-25): metas de venda por loja e mês, e opcionalmente por vendedor dentro da loja.
-- vendedor_id vazio = meta da loja. O mês é sempre o dia 1.
CREATE TABLE metas_venda (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  loja_id     uuid NOT NULL REFERENCES lojas(id),
  vendedor_id uuid REFERENCES funcionarios(id),
  mes         date NOT NULL CHECK (mes = date_trunc('month', mes)::date),
  valor       numeric(14,2) NOT NULL CHECK (valor > 0),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX metas_venda_loja_uq ON metas_venda (tenant_id, loja_id, mes) WHERE vendedor_id IS NULL;
CREATE UNIQUE INDEX metas_venda_vendedor_uq ON metas_venda (tenant_id, loja_id, mes, vendedor_id) WHERE vendedor_id IS NOT NULL;
CREATE INDEX metas_venda_mes_idx ON metas_venda (tenant_id, mes);

ALTER TABLE metas_venda ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON metas_venda USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE metas_venda;
