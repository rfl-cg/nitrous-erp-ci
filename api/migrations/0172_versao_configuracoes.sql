-- +goose Up
ALTER TABLE tenants ADD COLUMN versoes_configuracao jsonb NOT NULL DEFAULT '{}';

ALTER TABLE contadores ADD COLUMN updated_at timestamptz NOT NULL DEFAULT clock_timestamp();

-- +goose StatementBegin
CREATE FUNCTION app_avanca_versao_contador() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.updated_at := greatest(clock_timestamp(), OLD.updated_at + interval '1 microsecond');
  RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER contadores_updated_at BEFORE UPDATE OF valor ON contadores
  FOR EACH ROW WHEN (OLD.valor IS DISTINCT FROM NEW.valor) EXECUTE FUNCTION app_avanca_versao_contador();

-- +goose Down
DROP TRIGGER contadores_updated_at ON contadores;
DROP FUNCTION app_avanca_versao_contador();
ALTER TABLE contadores DROP COLUMN updated_at;
ALTER TABLE tenants DROP COLUMN versoes_configuracao;
