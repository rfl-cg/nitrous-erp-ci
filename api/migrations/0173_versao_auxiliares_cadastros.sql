-- +goose Up
ALTER TABLE tipos_contato ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE tipos_endereco ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE campos_extras ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();

CREATE TRIGGER tipos_contato_updated_at BEFORE UPDATE ON tipos_contato FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER tipos_endereco_updated_at BEFORE UPDATE ON tipos_endereco FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER campos_extras_updated_at BEFORE UPDATE ON campos_extras FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();

-- +goose Down
DROP TRIGGER campos_extras_updated_at ON campos_extras;
DROP TRIGGER tipos_endereco_updated_at ON tipos_endereco;
DROP TRIGGER tipos_contato_updated_at ON tipos_contato;

ALTER TABLE campos_extras DROP COLUMN updated_at;
ALTER TABLE tipos_endereco DROP COLUMN updated_at;
ALTER TABLE tipos_contato DROP COLUMN updated_at;
