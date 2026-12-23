-- +goose Up
-- PERM-22: as versões do motor de acesso (spec §6.5) sobem sozinhas quando a nova camada muda, para nenhum caminho de escrita esquecer.
-- Mudou o tipo ou as negações de um grupo: sobe a versão da política da empresa (invalida o cache de todos). Mudou grupo adicional ou ajuste
-- de uma pessoa: sobe a versão dela. As funções são SECURITY DEFINER com search_path fixo e mexem só na empresa/pessoa do próprio registro.

CREATE TRIGGER grupos_acesso_politica_v2 AFTER UPDATE OF tipo, negadas ON grupos_acesso
  FOR EACH ROW WHEN (OLD.tipo IS DISTINCT FROM NEW.tipo OR OLD.negadas IS DISTINCT FROM NEW.negadas) EXECUTE FUNCTION app_politica_sobe();

-- +goose StatementBegin
CREATE FUNCTION app_acesso_camada_sobe() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF TG_OP IN ('UPDATE', 'DELETE') THEN
    UPDATE users SET acesso_versao = acesso_versao + 1 WHERE id = OLD.usuario_id AND tenant_id = OLD.tenant_id;
  END IF;
  IF TG_OP IN ('UPDATE', 'INSERT') THEN
    UPDATE users SET acesso_versao = acesso_versao + 1 WHERE id = NEW.usuario_id AND tenant_id = NEW.tenant_id;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER usuario_grupos_acesso_versao AFTER INSERT OR UPDATE OR DELETE ON usuario_grupos
  FOR EACH ROW EXECUTE FUNCTION app_acesso_camada_sobe();
CREATE TRIGGER usuario_ajustes_acesso_versao AFTER INSERT OR UPDATE OR DELETE ON usuario_ajustes
  FOR EACH ROW EXECUTE FUNCTION app_acesso_camada_sobe();

-- +goose Down
DROP TRIGGER usuario_ajustes_acesso_versao ON usuario_ajustes;
DROP TRIGGER usuario_grupos_acesso_versao ON usuario_grupos;
DROP FUNCTION app_acesso_camada_sobe();
DROP TRIGGER grupos_acesso_politica_v2 ON grupos_acesso;
