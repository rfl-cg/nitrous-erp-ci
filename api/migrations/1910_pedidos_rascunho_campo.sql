-- +goose Up
-- campo-54: o rascunho do vendedor que já virou pedido não vira outro, mesmo depois de a chave de idempotência vencer (24 h).
ALTER TABLE pedidos ADD COLUMN offline_id uuid;
CREATE UNIQUE INDEX pedidos_offline_id ON pedidos (tenant_id, created_by, offline_id) WHERE offline_id IS NOT NULL;

-- +goose Down
DROP INDEX pedidos_offline_id;
ALTER TABLE pedidos DROP COLUMN offline_id;
