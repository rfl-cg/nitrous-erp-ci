-- REG-03: os casos em que nenhum índice existente serve.
--  * Caminho de uma operação: procura por operacao_id sem janela de datas; sem índice, é varredura de audit_log e de eventos.
--  * Central do dono: procura a trilha de acesso por data SEM empresa, e todos os índices dela começam por tenant_id. A tabela é
--    particionada e o Postgres não aceita CONCURRENTLY no pai: o índice é comum (trava só a escrita da trilha enquanto é criado,
--    com lock_timeout para não enfileirar ninguém); as partições novas o herdam.
-- +goose NO TRANSACTION

-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS audit_log_operacao_idx ON audit_log (operacao_id) WHERE operacao_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS eventos_operacao_idx ON eventos (operacao_id) WHERE operacao_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS evento_entregas_operacao_idx ON evento_entregas (operacao_id) WHERE operacao_id IS NOT NULL;
-- «Ao vivo» repete a consulta a cada poucos segundos: sem índice por data, o console varreria estas duas tabelas inteiras.
CREATE INDEX CONCURRENTLY IF NOT EXISTS banco_api_eventos_periodo_idx ON banco_api_eventos (created_at);
CREATE INDEX CONCURRENTLY IF NOT EXISTS nota_eventos_periodo_idx ON nota_eventos (created_at);
SET lock_timeout = '10s';
CREATE INDEX IF NOT EXISTS acesso_log_periodo_idx ON acesso_log (criado_em);
RESET lock_timeout;

-- +goose Down
DROP INDEX IF EXISTS acesso_log_periodo_idx;
DROP INDEX CONCURRENTLY IF EXISTS nota_eventos_periodo_idx;
DROP INDEX CONCURRENTLY IF EXISTS banco_api_eventos_periodo_idx;
DROP INDEX CONCURRENTLY IF EXISTS evento_entregas_operacao_idx;
DROP INDEX CONCURRENTLY IF EXISTS eventos_operacao_idx;
DROP INDEX CONCURRENTLY IF EXISTS audit_log_operacao_idx;
