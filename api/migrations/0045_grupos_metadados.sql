-- +goose Up
ALTER TABLE grupos_acesso ADD COLUMN created_by uuid REFERENCES users(id), ADD COLUMN updated_at timestamptz;
SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE grupos_acesso DROP COLUMN created_by, DROP COLUMN updated_at;
