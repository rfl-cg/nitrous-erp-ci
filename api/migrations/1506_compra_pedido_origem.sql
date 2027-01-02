-- COM-03: a compra criada de um XML guarda o pedido de compra a que foi conferida e o resultado da conferência em três vias
-- (pedido × nota × recebido). Só registro: nada bloqueia nem se apaga. Sem tabela nova: a RLS e o teste de isolamento de `compras` já cobrem.

-- +goose Up
ALTER TABLE compras
  ADD COLUMN pedido_origem_id uuid REFERENCES compras(id),
  ADD COLUMN conferencia jsonb,
  ADD CONSTRAINT compras_pedido_origem_diferente CHECK (pedido_origem_id IS NULL OR pedido_origem_id <> id);
CREATE INDEX compras_pedido_origem_idx ON compras (pedido_origem_id) WHERE pedido_origem_id IS NOT NULL;
SELECT app_fk_tenant();

-- +goose Down
DROP INDEX compras_pedido_origem_idx;
ALTER TABLE compras DROP CONSTRAINT compras_pedido_origem_id_tenant_fk, DROP CONSTRAINT compras_pedido_origem_diferente,
  DROP COLUMN conferencia, DROP COLUMN pedido_origem_id;
