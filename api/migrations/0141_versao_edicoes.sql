-- +goose Up
CREATE TRIGGER compras_updated_at BEFORE UPDATE ON compras FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
CREATE TRIGGER lancamentos_updated_at BEFORE UPDATE ON lancamentos FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();

ALTER TABLE tabelas_preco ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
CREATE TRIGGER tabelas_preco_updated_at BEFORE UPDATE ON tabelas_preco FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
CREATE TRIGGER fiscal_grupos_updated_at BEFORE UPDATE ON fiscal_grupos FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
CREATE TRIGGER fiscal_naturezas_updated_at BEFORE UPDATE ON fiscal_naturezas FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();

-- +goose Down
DROP TRIGGER fiscal_naturezas_updated_at ON fiscal_naturezas;
DROP TRIGGER fiscal_grupos_updated_at ON fiscal_grupos;
DROP TRIGGER tabelas_preco_updated_at ON tabelas_preco;
ALTER TABLE tabelas_preco DROP COLUMN updated_at;
DROP TRIGGER lancamentos_updated_at ON lancamentos;
DROP TRIGGER compras_updated_at ON compras;
