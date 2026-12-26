-- +goose Up
-- Não altera a 0012: ela já pode estar aplicada em outros ambientes.
-- Dados conflitantes fazem a migration falhar, sem apagar ou escolher uma nota.
DROP INDEX notas_fiscais_numero_uq;
CREATE UNIQUE INDEX notas_fiscais_numero_uq
  ON notas_fiscais (tenant_id, loja_id, modelo, serie, numero)
  WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX notas_fiscais_pedido_ativo_uq
  ON notas_fiscais (tenant_id, pedido_id, modelo)
  WHERE pedido_id IS NOT NULL AND deleted_at IS NULL AND status <> 'cancelada';
CREATE UNIQUE INDEX notas_fiscais_transferencia_ativa_uq
  ON notas_fiscais (tenant_id, transferencia_id)
  WHERE transferencia_id IS NOT NULL AND deleted_at IS NULL AND status <> 'cancelada';

ALTER TABLE nota_itens ADD COLUMN grupo_id uuid REFERENCES fiscal_grupos(id);
UPDATE nota_itens i SET grupo_id = g.id
FROM fiscal_grupos g WHERE g.tenant_id = i.tenant_id AND g.nome = i.grupo_nome;

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE nota_itens DROP COLUMN grupo_id;
DROP INDEX notas_fiscais_pedido_ativo_uq;
DROP INDEX notas_fiscais_transferencia_ativa_uq;
DROP INDEX notas_fiscais_numero_uq;
CREATE UNIQUE INDEX notas_fiscais_numero_uq
  ON notas_fiscais (tenant_id, loja_id, modelo, serie, numero)
  WHERE origem <> 'importada' AND deleted_at IS NULL;
