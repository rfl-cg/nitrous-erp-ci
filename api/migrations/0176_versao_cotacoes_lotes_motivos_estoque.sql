-- +goose Up
ALTER TABLE item_lotes ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE motivos_perda_estoque ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();

CREATE TRIGGER cotacoes_updated_at BEFORE UPDATE ON cotacoes FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER item_lotes_updated_at BEFORE UPDATE ON item_lotes FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER motivos_perda_estoque_updated_at BEFORE UPDATE ON motivos_perda_estoque FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();

-- +goose Down
DROP TRIGGER motivos_perda_estoque_updated_at ON motivos_perda_estoque;
DROP TRIGGER item_lotes_updated_at ON item_lotes;
DROP TRIGGER cotacoes_updated_at ON cotacoes;

ALTER TABLE motivos_perda_estoque DROP COLUMN updated_at;
ALTER TABLE item_lotes DROP COLUMN updated_at;
