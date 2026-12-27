-- +goose Up
ALTER TABLE users ADD COLUMN email_troca_id uuid,
                  ADD COLUMN email_troca_expira_em timestamptz,
                  ADD COLUMN email_troca_revogou_sessoes boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE users DROP COLUMN email_troca_id,
                  DROP COLUMN email_troca_expira_em,
                  DROP COLUMN email_troca_revogou_sessoes;
