-- +goose NO TRANSACTION
-- +goose Up
-- CEL-12: o livro de movimentações filtra por loja e lista do mais novo para o mais antigo (created_at, id). Sem este índice,
-- cada página ordenava todos os movimentos da loja.
-- CONCURRENTLY, fora de transação (como a 1529 e a 1608): as escritas não esperam a montagem. Se ela for interrompida, o índice
-- fica INVÁLIDO e o IF NOT EXISTS o pularia: apague-o (DROP INDEX estoque_movimentos_loja_data_idx) e rode a migration de novo.
CREATE INDEX CONCURRENTLY IF NOT EXISTS estoque_movimentos_loja_data_idx ON estoque_movimentos (tenant_id, loja_id, created_at DESC, id DESC);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS estoque_movimentos_loja_data_idx;
