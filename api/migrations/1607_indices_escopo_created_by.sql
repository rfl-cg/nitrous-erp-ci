-- +goose NO TRANSACTION
-- +goose Up
-- PERM-05: o escopo «só os meus» (acesso/donos.go) filtra pedidos, clientes e contas a receber por «vendedor_id = ANY(...) OR
-- created_by = ANY(...)». Sem índice em created_by o OR não vira BitmapOr e as listas com escopo ativo filtram depois do índice de
-- data. Estes índices só servem a quem liga o escopo; quem não liga não lê por eles (custo: um pouco na gravação).
-- Parciais (created_by IS NOT NULL): linhas importadas ou do sistema sem autor não entram.
-- CONCURRENTLY, fora de transação (como a 1529): em produção as escritas não esperam a montagem. Montagem interrompida deixa o
-- índice INVÁLIDO e o IF NOT EXISTS o pularia: apague-o (DROP INDEX <nome>) e rode a migration de novo.
CREATE INDEX CONCURRENTLY IF NOT EXISTS pedidos_created_by_idx ON pedidos (tenant_id, created_by) WHERE created_by IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS pessoas_created_by_idx ON pessoas (tenant_id, created_by) WHERE created_by IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS lancamentos_created_by_idx ON lancamentos (tenant_id, created_by) WHERE created_by IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS lancamentos_created_by_idx;
DROP INDEX CONCURRENTLY IF EXISTS pessoas_created_by_idx;
DROP INDEX CONCURRENTLY IF EXISTS pedidos_created_by_idx;
