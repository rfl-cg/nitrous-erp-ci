-- +goose Up
-- PERM-34 (prontidão do piloto): toda troca de acesso_config.modo (sombra, ativo ou a volta a compat) fica no histórico da empresa, venha de onde vier
-- (a tela, uma consulta de operação, o ensaio de reversão). O relatório do piloto usa estas linhas para saber desde quando a empresa está em sombra.
-- Só grava o antes e o depois do modo: nenhum dado pessoal. Não muda nenhum comportamento: sem troca de modo, nada é gravado.
-- +goose StatementBegin
CREATE FUNCTION app_acesso_modo_auditoria() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, ator_nome, canal, dados)
  VALUES (gen_random_uuid(), NEW.tenant_id, 'politica', NEW.tenant_id, 'modo_alterado', 'sistema', 'Operação', 'banco',
          jsonb_build_object('antes', OLD.modo, 'depois', NEW.modo));
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER acesso_config_modo_auditoria AFTER UPDATE OF modo ON acesso_config
  FOR EACH ROW WHEN (OLD.modo IS DISTINCT FROM NEW.modo) EXECUTE FUNCTION app_acesso_modo_auditoria();

-- +goose Down
DROP TRIGGER acesso_config_modo_auditoria ON acesso_config;
DROP FUNCTION app_acesso_modo_auditoria();
