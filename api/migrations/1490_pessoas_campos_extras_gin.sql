-- +goose NO TRANSACTION
-- +goose Up
-- CRM-G15: índice GIN dos campos extras de pessoas (filtro por campo filtrável). Em tabela grande, sem travar as escritas.
CREATE INDEX CONCURRENTLY IF NOT EXISTS pessoas_campos_extras_gin ON pessoas USING gin (campos_extras jsonb_path_ops);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS pessoas_campos_extras_gin;
