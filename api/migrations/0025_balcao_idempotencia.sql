-- +goose Up
-- Chave de idempotência da venda do PDV: o mesmo pedido de "Finalizar venda" repetido (F6 duas vezes, rede que
-- reenvia) devolve a venda já gravada em vez de criar outra. A chave é gerada pelo PDV a cada venda.
ALTER TABLE pedidos ADD COLUMN chave_idempotencia text;
CREATE UNIQUE INDEX pedidos_chave_idempotencia ON pedidos (tenant_id, chave_idempotencia) WHERE chave_idempotencia IS NOT NULL;

-- +goose Down
DROP INDEX pedidos_chave_idempotencia;
ALTER TABLE pedidos DROP COLUMN chave_idempotencia;
