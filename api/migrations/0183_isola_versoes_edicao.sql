-- +goose Up
ALTER TABLE cotacoes ADD COLUMN publico_atualizado_em timestamptz NOT NULL DEFAULT clock_timestamp();
ALTER TABLE campo_config ADD COLUMN edicao_atualizado_em timestamptz NOT NULL DEFAULT 'epoch';

DROP TRIGGER cotacoes_updated_at ON cotacoes;
CREATE TRIGGER cotacoes_updated_at BEFORE UPDATE ON cotacoes FOR EACH ROW
  WHEN (OLD.* IS DISTINCT FROM NEW.*) EXECUTE FUNCTION app_avanca_versao_edicao();

DROP TRIGGER contas_bancarias_updated_at ON contas_bancarias;
CREATE TRIGGER contas_bancarias_updated_at BEFORE UPDATE ON contas_bancarias FOR EACH ROW
  WHEN ((to_jsonb(OLD) - 'ultima_atualizacao') IS DISTINCT FROM (to_jsonb(NEW) - 'ultima_atualizacao'))
  EXECUTE FUNCTION app_avanca_versao_edicao();

DROP TRIGGER pessoas_updated_at ON pessoas;
CREATE TRIGGER pessoas_updated_at BEFORE UPDATE ON pessoas FOR EACH ROW
  WHEN ((to_jsonb(OLD) - 'cobranca_saida_atualizado_em') IS DISTINCT FROM (to_jsonb(NEW) - 'cobranca_saida_atualizado_em'))
  EXECUTE FUNCTION app_toca_updated_at();

-- +goose Down
DROP TRIGGER pessoas_updated_at ON pessoas;
CREATE TRIGGER pessoas_updated_at BEFORE UPDATE ON pessoas FOR EACH ROW
  WHEN (OLD.* IS DISTINCT FROM NEW.*) EXECUTE FUNCTION app_toca_updated_at();

DROP TRIGGER contas_bancarias_updated_at ON contas_bancarias;
CREATE TRIGGER contas_bancarias_updated_at BEFORE UPDATE ON contas_bancarias FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();

DROP TRIGGER cotacoes_updated_at ON cotacoes;
CREATE TRIGGER cotacoes_updated_at BEFORE UPDATE ON cotacoes FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();

ALTER TABLE campo_config DROP COLUMN edicao_atualizado_em;
ALTER TABLE cotacoes DROP COLUMN publico_atualizado_em;
