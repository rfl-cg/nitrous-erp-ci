-- svc-55: NF-e pelo servidor de contingência (SVC-AN/SVC-RS, NT 2013.007). Chave por empresa, desligada por padrão.
-- A NF-e normal enviada sem resposta e substituída pela SVC fica guardada (ligada pela contingencia_substituta_id) e não conta
-- mais como a nota ativa da transferência nem da devolução, como o índice por pedido já fazia desde a 0033.
-- +goose Up
ALTER TABLE tenant_config ADD COLUMN nfe_svc boolean NOT NULL DEFAULT false;

DROP INDEX notas_fiscais_transferencia_ativa_uq;
CREATE UNIQUE INDEX notas_fiscais_transferencia_ativa_uq
  ON notas_fiscais (tenant_id, transferencia_id)
  WHERE transferencia_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada', 'denegada', 'inutilizada') AND contingencia_substituta_id IS NULL;

DROP INDEX nota_devolucao_venda_ativa;
CREATE UNIQUE INDEX nota_devolucao_venda_ativa ON notas_fiscais (tenant_id, devolucao_venda_id)
  WHERE devolucao_venda_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada') AND contingencia_substituta_id IS NULL;

DROP INDEX nota_devolucao_compra_ativa;
CREATE UNIQUE INDEX nota_devolucao_compra_ativa ON notas_fiscais (tenant_id, devolucao_compra_id)
  WHERE devolucao_compra_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada') AND contingencia_substituta_id IS NULL;

-- +goose Down
DROP INDEX nota_devolucao_compra_ativa;
CREATE UNIQUE INDEX nota_devolucao_compra_ativa ON notas_fiscais (tenant_id, devolucao_compra_id)
  WHERE devolucao_compra_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada');
DROP INDEX nota_devolucao_venda_ativa;
CREATE UNIQUE INDEX nota_devolucao_venda_ativa ON notas_fiscais (tenant_id, devolucao_venda_id)
  WHERE devolucao_venda_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada');
DROP INDEX notas_fiscais_transferencia_ativa_uq;
CREATE UNIQUE INDEX notas_fiscais_transferencia_ativa_uq
  ON notas_fiscais (tenant_id, transferencia_id)
  WHERE transferencia_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada', 'denegada', 'inutilizada');
ALTER TABLE tenant_config DROP COLUMN nfe_svc;
