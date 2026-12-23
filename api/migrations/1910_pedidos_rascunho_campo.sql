-- +goose NO TRANSACTION
-- +goose Up
-- campo-54: o rascunho do vendedor que já virou pedido não vira outro, mesmo depois de a chave de idempotência vencer (24 h).
-- `offline_conteudo` é o resumo (SHA-256) do que veio naquele envio: diz se um novo envio do mesmo rascunho é o mesmo.
-- CONCURRENTLY, fora de transação (como a 1529 e a 1608): as vendas não esperam a montagem. Se ela for interrompida, o índice fica
-- INVÁLIDO e o IF NOT EXISTS o pularia: apague-o (DROP INDEX pedidos_offline_id) e rode a migration de novo.
ALTER TABLE pedidos ADD COLUMN IF NOT EXISTS offline_id uuid, ADD COLUMN IF NOT EXISTS offline_conteudo text;
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS pedidos_offline_id ON pedidos (tenant_id, created_by, offline_id) WHERE offline_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS pedidos_offline_id;
ALTER TABLE pedidos DROP COLUMN IF EXISTS offline_id, DROP COLUMN IF EXISTS offline_conteudo;
