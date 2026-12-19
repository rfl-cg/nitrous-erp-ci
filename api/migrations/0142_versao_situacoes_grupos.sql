-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_avanca_versao_edicao() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.updated_at := greatest(clock_timestamp(), coalesce(OLD.updated_at, OLD.created_at) + interval '1 microsecond');
  RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER situacoes_compra_updated_at BEFORE UPDATE ON situacoes_compra
  FOR EACH ROW WHEN ((to_jsonb(OLD) - 'ordem' - 'updated_at') IS DISTINCT FROM (to_jsonb(NEW) - 'ordem' - 'updated_at')) EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER situacoes_pedido_updated_at BEFORE UPDATE ON situacoes_pedido
  FOR EACH ROW WHEN ((to_jsonb(OLD) - 'ordem' - 'updated_at') IS DISTINCT FROM (to_jsonb(NEW) - 'ordem' - 'updated_at')) EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER situacoes_financeiro_updated_at BEFORE UPDATE ON situacoes_financeiro
  FOR EACH ROW WHEN ((to_jsonb(OLD) - 'ordem' - 'updated_at') IS DISTINCT FROM (to_jsonb(NEW) - 'ordem' - 'updated_at')) EXECUTE FUNCTION app_avanca_versao_edicao();

CREATE TRIGGER grupos_acesso_updated_at BEFORE UPDATE ON grupos_acesso
  FOR EACH ROW WHEN (OLD.* IS DISTINCT FROM NEW.*) EXECUTE FUNCTION app_avanca_versao_edicao();

-- +goose Down
DROP TRIGGER grupos_acesso_updated_at ON grupos_acesso;
DROP TRIGGER situacoes_financeiro_updated_at ON situacoes_financeiro;
DROP TRIGGER situacoes_pedido_updated_at ON situacoes_pedido;
DROP TRIGGER situacoes_compra_updated_at ON situacoes_compra;
DROP FUNCTION app_avanca_versao_edicao();
