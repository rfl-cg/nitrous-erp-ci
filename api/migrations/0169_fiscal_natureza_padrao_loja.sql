-- +goose Up
CREATE TABLE fiscal_naturezas_padroes_loja (
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  loja_id uuid NOT NULL REFERENCES lojas(id) ON DELETE CASCADE,
  natureza_id uuid NOT NULL REFERENCES fiscal_naturezas(id) ON DELETE CASCADE,
  padrao text NOT NULL CHECK (padrao IN ('venda','venda_contribuinte','cupom_fiscal','compra','transferencia')),
  PRIMARY KEY (tenant_id, loja_id, padrao),
  UNIQUE (tenant_id, natureza_id, loja_id)
);

ALTER TABLE fiscal_naturezas_padroes_loja ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fiscal_naturezas_padroes_loja
  USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE fiscal_naturezas_padroes_loja;
