-- LX-04: a carteira em risco lê as últimas vendas de cada cliente (janela de 2 anos). Índice parcial só das vendas vivas,
-- na ordem da consulta (cliente, data mais recente primeiro).

-- +goose Up
CREATE INDEX pedidos_carteira_idx ON pedidos (tenant_id, cliente_id, data_venda DESC) WHERE etapa = 'venda' AND deleted_at IS NULL;

-- +goose Down
DROP INDEX IF EXISTS pedidos_carteira_idx;
