-- +goose Up
-- PEN-01-FIX (M1): toda requisição autenticada confere se a família do refresh token segue viva (iam.Verify). O índice parcial cobre o
-- caso comum, a família com token vigente (revoked_at nulo).
CREATE INDEX refresh_tokens_familia_viva ON refresh_tokens (family_id) WHERE revoked_at IS NULL;

-- +goose Down
DROP INDEX refresh_tokens_familia_viva;
