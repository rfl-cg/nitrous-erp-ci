-- +goose Up
ALTER TABLE centros_custo ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE contas_bancarias ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE plano_contas ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE categorias_dre ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE tabelas_rateio ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();

CREATE TRIGGER centros_custo_updated_at BEFORE UPDATE ON centros_custo FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER contas_bancarias_updated_at BEFORE UPDATE ON contas_bancarias FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER contas_fixas_updated_at BEFORE UPDATE ON contas_fixas FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER plano_contas_updated_at BEFORE UPDATE ON plano_contas FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER categorias_dre_updated_at BEFORE UPDATE ON categorias_dre FOR EACH ROW
  WHEN ((to_jsonb(OLD) - 'ordem') IS DISTINCT FROM (to_jsonb(NEW) - 'ordem')) EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER tabelas_rateio_updated_at BEFORE UPDATE ON tabelas_rateio FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER conciliacao_regras_updated_at BEFORE UPDATE ON conciliacao_regras FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();

ALTER TABLE financeiro_config ADD COLUMN cobranca_passos_atualizado_em timestamptz NOT NULL DEFAULT 'epoch';
ALTER TABLE pessoas ADD COLUMN cobranca_saida_atualizado_em timestamptz NOT NULL DEFAULT 'epoch';

-- +goose Down
ALTER TABLE pessoas DROP COLUMN cobranca_saida_atualizado_em;
ALTER TABLE financeiro_config DROP COLUMN cobranca_passos_atualizado_em;
DROP TRIGGER conciliacao_regras_updated_at ON conciliacao_regras;
DROP TRIGGER tabelas_rateio_updated_at ON tabelas_rateio;
DROP TRIGGER categorias_dre_updated_at ON categorias_dre;
DROP TRIGGER plano_contas_updated_at ON plano_contas;
DROP TRIGGER contas_fixas_updated_at ON contas_fixas;
DROP TRIGGER contas_bancarias_updated_at ON contas_bancarias;
DROP TRIGGER centros_custo_updated_at ON centros_custo;

ALTER TABLE tabelas_rateio DROP COLUMN updated_at;
ALTER TABLE categorias_dre DROP COLUMN updated_at;
ALTER TABLE plano_contas DROP COLUMN updated_at;
ALTER TABLE contas_bancarias DROP COLUMN updated_at;
ALTER TABLE centros_custo DROP COLUMN updated_at;
