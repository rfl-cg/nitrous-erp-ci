-- +goose Up
ALTER TABLE lojas ADD COLUMN logo_id uuid REFERENCES anexos(id);
SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE lojas DROP COLUMN logo_id;
