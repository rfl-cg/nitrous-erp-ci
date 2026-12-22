-- +goose Up
ALTER TABLE unidades ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE grades ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();

CREATE TRIGGER unidades_updated_at BEFORE UPDATE ON unidades FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER grades_updated_at BEFORE UPDATE ON grades FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
DROP TRIGGER grupos_produtos_updated_at ON grupos_produtos;
CREATE TRIGGER grupos_produtos_updated_at BEFORE UPDATE ON grupos_produtos FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER modelos_etiqueta_updated_at BEFORE UPDATE ON modelos_etiqueta FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();

-- +goose Down
DROP TRIGGER modelos_etiqueta_updated_at ON modelos_etiqueta;
DROP TRIGGER grupos_produtos_updated_at ON grupos_produtos;
CREATE TRIGGER grupos_produtos_updated_at BEFORE UPDATE ON grupos_produtos FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
DROP TRIGGER grades_updated_at ON grades;
DROP TRIGGER unidades_updated_at ON unidades;

ALTER TABLE grades DROP COLUMN updated_at;
ALTER TABLE unidades DROP COLUMN updated_at;
