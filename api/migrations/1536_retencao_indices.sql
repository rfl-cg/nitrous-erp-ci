-- DB-01: índices por data que o expurgo usa (varre entre empresas). CONCURRENTLY e fora de transação, porque tabelas como
-- refresh_tokens, webhook_entregas e integracoes_eventos podem ser grandes em produção e o índice não pode travar escrita.
-- +goose NO TRANSACTION

-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS webhook_entregas_expurgo_idx ON webhook_entregas (criado_em) WHERE estado <> 'pendente';
CREATE INDEX CONCURRENTLY IF NOT EXISTS refresh_tokens_expurgo_idx ON refresh_tokens (expires_at);
CREATE INDEX CONCURRENTLY IF NOT EXISTS oauth_codigos_expurgo_idx ON oauth_codigos (expires_at);
CREATE INDEX CONCURRENTLY IF NOT EXISTS oauth_tokens_expurgo_idx ON oauth_tokens (expires_at);
CREATE INDEX CONCURRENTLY IF NOT EXISTS senha_redefinicoes_expurgo_idx ON senha_redefinicoes (expires_at);
CREATE INDEX CONCURRENTLY IF NOT EXISTS email_codigos_expurgo_idx ON email_codigos (expira_em);
CREATE INDEX CONCURRENTLY IF NOT EXISTS cliente_portal_links_expurgo_idx ON cliente_portal_links (expira_em);
CREATE INDEX CONCURRENTLY IF NOT EXISTS integracoes_eventos_expurgo_idx ON integracoes_eventos (em);
CREATE INDEX CONCURRENTLY IF NOT EXISTS geocodificacoes_expurgo_idx ON geocodificacoes (consultado_em);
CREATE INDEX CONCURRENTLY IF NOT EXISTS importacoes_expurgo_idx ON importacoes (created_at) WHERE status = 'mapeamento';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS importacoes_expurgo_idx;
DROP INDEX CONCURRENTLY IF EXISTS cliente_portal_links_expurgo_idx;
DROP INDEX CONCURRENTLY IF EXISTS geocodificacoes_expurgo_idx;
DROP INDEX CONCURRENTLY IF EXISTS integracoes_eventos_expurgo_idx;
DROP INDEX CONCURRENTLY IF EXISTS email_codigos_expurgo_idx;
DROP INDEX CONCURRENTLY IF EXISTS senha_redefinicoes_expurgo_idx;
DROP INDEX CONCURRENTLY IF EXISTS oauth_tokens_expurgo_idx;
DROP INDEX CONCURRENTLY IF EXISTS oauth_codigos_expurgo_idx;
DROP INDEX CONCURRENTLY IF EXISTS refresh_tokens_expurgo_idx;
DROP INDEX CONCURRENTLY IF EXISTS webhook_entregas_expurgo_idx;
