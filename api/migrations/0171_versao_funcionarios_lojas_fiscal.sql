-- +goose Up
ALTER TABLE lojas ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();

CREATE TRIGGER lojas_updated_at BEFORE UPDATE ON lojas
  FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER funcionarios_updated_at BEFORE UPDATE ON funcionarios
  FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER notas_fiscais_updated_at BEFORE UPDATE ON notas_fiscais
  FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER notas_servico_updated_at BEFORE UPDATE ON notas_servico
  FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER nfse_atividades_updated_at BEFORE UPDATE ON nfse_atividades
  FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();

-- +goose Down
DROP TRIGGER nfse_atividades_updated_at ON nfse_atividades;
DROP TRIGGER notas_servico_updated_at ON notas_servico;
DROP TRIGGER notas_fiscais_updated_at ON notas_fiscais;
DROP TRIGGER funcionarios_updated_at ON funcionarios;
DROP TRIGGER lojas_updated_at ON lojas;
ALTER TABLE lojas DROP COLUMN updated_at;
