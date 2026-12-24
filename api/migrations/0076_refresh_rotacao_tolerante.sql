-- +goose Up
-- S-07: a rotação do refresh token tolera a carga abortada. A navegação que aborta a resposta (recarregar durante o
-- carregamento, rede de celular) deixava o navegador com o cookie antigo, já revogado, e o usuário caía no login.
--
-- Como a tolerância é guardada: a rotação grava rotated_at e põe revoked_at NO FUTURO (rotated_at + janela, iam.refreshGraca).
-- Um token vale quando revoked_at IS NULL OU revoked_at > statement_timestamp() após travar o usuário; o rotado ainda pode ser reapresentado até a janela fechar, no
-- máximo reuse_count < iam.refreshReusos vezes. Por ter revoked_at preenchido, o código anterior ao S-07 (rollback do
-- deploy, que não desfaz migrations: docs/PRODUCAO.md §14) e o Down abaixo recusam todo token rotado: o predicado antigo
-- `revoked_at IS NULL AND expires_at > now()` nunca os aceita.
-- Revogação em massa (logout, troca de senha, desativação) grava revoked_at = now() onde o token ainda vale (inclusive o rotado em janela).
--
-- family_id: toda sessão nasce com uma família (o próprio id no login) que os sucessores herdam. Logout, teto de reusos e reuso
-- do token rotado fora da janela (RFC 9700 §4.14.2) revogam a família inteira, sem deixar ramos vivos. O default cobre o código antigo.
ALTER TABLE refresh_tokens ADD COLUMN rotated_at timestamptz, ADD COLUMN reuse_count smallint NOT NULL DEFAULT 0, ADD COLUMN family_id uuid, ADD COLUMN parent_id uuid;
UPDATE refresh_tokens SET family_id = id;
ALTER TABLE refresh_tokens ALTER COLUMN family_id SET NOT NULL, ALTER COLUMN family_id SET DEFAULT gen_random_uuid();
GRANT UPDATE (rotated_at, reuse_count) ON refresh_tokens TO nitrous_sys;
-- revogação da família e varredura dos tokens vigentes do usuário (revoked_at NULL ou no futuro: não cabe em índice parcial, now() não é imutável)
-- parent_id começa NULL nos tokens existentes e nos logins. A renovação registra o antecessor para substituir o ramo em reuso.
CREATE INDEX refresh_tokens_pai ON refresh_tokens (parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX refresh_tokens_familia ON refresh_tokens (family_id);
CREATE INDEX refresh_tokens_user_vigentes ON refresh_tokens (user_id, revoked_at);

-- +goose Down
-- o token rotado volta a valer só como revogado: revoked_at passa a ser o instante da rotação (o que o código antigo gravava)
UPDATE refresh_tokens SET revoked_at = LEAST(revoked_at, rotated_at) WHERE rotated_at IS NOT NULL;
DROP INDEX refresh_tokens_user_vigentes;
DROP INDEX refresh_tokens_familia;
DROP INDEX refresh_tokens_pai;
ALTER TABLE refresh_tokens DROP COLUMN rotated_at, DROP COLUMN reuse_count, DROP COLUMN family_id, DROP COLUMN parent_id;
