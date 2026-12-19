-- EST-07: a idade do estoque e o estoque parado buscam a última entrada de cada produto e loja no razão.
-- +goose Up
CREATE INDEX IF NOT EXISTS estoque_movimentos_item_loja_idx ON estoque_movimentos (tenant_id, item_id, loja_id, created_at);

-- +goose Down
DROP INDEX IF EXISTS estoque_movimentos_item_loja_idx;
