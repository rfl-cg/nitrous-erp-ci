-- +goose Up
-- Toda tabela criada pelas próximas migrations já nasce acessível ao papel da aplicação
-- (o RLS continua valendo; isto só concede o acesso básico).
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
SELECT 1;
