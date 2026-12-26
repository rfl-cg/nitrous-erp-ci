-- +goose Up
ALTER TABLE notas_fiscais ADD COLUMN devolucao_venda_id uuid REFERENCES devolucoes(id),
  ADD COLUMN devolucao_compra_id uuid REFERENCES devolucoes_compra(id),
  ADD CONSTRAINT notas_fiscais_devolucao_check CHECK (
    num_nonnulls(devolucao_venda_id, devolucao_compra_id) <= 1 AND
    (devolucao_venda_id IS NULL OR (modelo = 55 AND finalidade = 4 AND tipo_operacao = 0)) AND
    (devolucao_compra_id IS NULL OR (modelo = 55 AND finalidade = 4 AND tipo_operacao = 1)));
CREATE UNIQUE INDEX nota_devolucao_venda_ativa ON notas_fiscais (tenant_id, devolucao_venda_id)
  WHERE devolucao_venda_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada');
CREATE UNIQUE INDEX nota_devolucao_compra_ativa ON notas_fiscais (tenant_id, devolucao_compra_id)
  WHERE devolucao_compra_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada');

ALTER TABLE nota_itens ALTER COLUMN valor_unit TYPE numeric(20,10);

ALTER TABLE compras ADD COLUMN xml_nfe_origem text;
ALTER TABLE compra_itens ADD COLUMN n_item_xml int CHECK (n_item_xml BETWEEN 1 AND 990);
CREATE INDEX compra_itens_n_item_xml ON compra_itens (compra_id, n_item_xml) WHERE n_item_xml IS NOT NULL;

ALTER TABLE fiscal_naturezas DROP CONSTRAINT fiscal_naturezas_padrao_check;
ALTER TABLE fiscal_naturezas ADD CHECK (padrao IN ('','venda','venda_contribuinte','cupom_fiscal','compra','transferencia','devolucao','devolucao_compra'));

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE nota_itens ALTER COLUMN valor_unit TYPE numeric(16,6);
UPDATE fiscal_naturezas SET padrao = '' WHERE padrao IN ('devolucao','devolucao_compra');
ALTER TABLE fiscal_naturezas DROP CONSTRAINT fiscal_naturezas_padrao_check;
ALTER TABLE fiscal_naturezas ADD CHECK (padrao IN ('','venda','venda_contribuinte','cupom_fiscal','compra','transferencia'));
ALTER TABLE compra_itens DROP COLUMN n_item_xml;
ALTER TABLE compras DROP COLUMN xml_nfe_origem;
ALTER TABLE notas_fiscais DROP COLUMN devolucao_venda_id, DROP COLUMN devolucao_compra_id;
