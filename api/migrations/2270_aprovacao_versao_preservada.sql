-- aprov-59b: a versão (updated_at) que a anonimização do cliente deixou num pedido que ninguém tinha mexido desde o pedido de aprovação.
-- O limite aprovado (PERM-09) continua valendo só enquanto o pedido estiver exatamente nela. A imagem anterior não lê a coluna.
-- +goose Up
SET LOCAL lock_timeout = '10s';
ALTER TABLE aprovacoes ADD COLUMN versao_preservada timestamptz;

-- +goose Down
ALTER TABLE aprovacoes DROP COLUMN versao_preservada;
