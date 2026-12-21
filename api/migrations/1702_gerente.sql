-- +goose Up
ALTER TABLE users ADD COLUMN tentativas_gerente timestamptz[] NOT NULL DEFAULT '{}';
ALTER TABLE aprovacoes ADD COLUMN gerente_id uuid REFERENCES funcionarios(id);
SELECT app_fk_tenant();
-- +goose Down
ALTER TABLE aprovacoes DROP COLUMN gerente_id;
ALTER TABLE users DROP COLUMN tentativas_gerente;
