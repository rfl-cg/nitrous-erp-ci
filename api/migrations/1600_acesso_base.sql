-- +goose Up
-- PERM-01 (Permissões v2, docs/modulos/permissoes-v2.md §8.1): versões da política (chave do cache do motor de acesso) e a configuração
-- de modos por empresa. Nada muda de comportamento: o motor nasce em modo compatível.
ALTER TABLE tenant_config ADD COLUMN politica_versao bigint NOT NULL DEFAULT 1;
ALTER TABLE users ADD COLUMN acesso_versao bigint NOT NULL DEFAULT 1;

CREATE TABLE acesso_config (
  tenant_id uuid PRIMARY KEY REFERENCES tenants(id),
  modo jsonb NOT NULL DEFAULT '{}',
  rede_rls boolean NOT NULL DEFAULT false,
  retencao_acesso_meses int NOT NULL DEFAULT 12 CHECK (retencao_acesso_meses BETWEEN 6 AND 60),
  atualizado_em timestamptz,
  atualizado_por uuid
);
ALTER TABLE acesso_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE acesso_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON acesso_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON acesso_config TO nitrous_app;
INSERT INTO acesso_config (tenant_id) SELECT id FROM tenants;

-- A consulta de sessão (nitrous_sys) lê a versão da empresa junto com o resto.
GRANT SELECT (tenant_id, politica_versao) ON tenant_config TO nitrous_sys;
CREATE POLICY sys_ler ON tenant_config FOR SELECT TO nitrous_sys USING (true);

-- As versões sobem por gatilho, para nenhum caminho de escrita (hoje ou de outra tarefa) esquecer de subir.
-- As funções são SECURITY DEFINER com search_path fixo: quem escreve (nitrous_app, no RLS da empresa) não precisa de UPDATE em tenant_config
-- nem em users por fora do próprio fluxo, e o gatilho nunca falha por causa do RLS. Cada uma mexe só na linha da própria empresa/pessoa do registro.
-- +goose StatementBegin
CREATE FUNCTION app_politica_sobe() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  UPDATE tenant_config SET politica_versao = politica_versao + 1
   WHERE tenant_id = CASE WHEN TG_OP = 'DELETE' THEN OLD.tenant_id ELSE NEW.tenant_id END;
  RETURN NULL;
END $$;
-- +goose StatementEnd
-- só quando o conjunto de permissões muda de fato (renomear o grupo não sobe a versão)
CREATE TRIGGER grupos_acesso_politica AFTER INSERT OR DELETE ON grupos_acesso
  FOR EACH ROW EXECUTE FUNCTION app_politica_sobe();
CREATE TRIGGER grupos_acesso_politica_perm AFTER UPDATE OF permissoes ON grupos_acesso
  FOR EACH ROW WHEN (OLD.permissoes IS DISTINCT FROM NEW.permissoes) EXECUTE FUNCTION app_politica_sobe();

-- +goose StatementBegin
CREATE FUNCTION app_acesso_users_sobe() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.acesso_versao := OLD.acesso_versao + 1;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER users_acesso_versao BEFORE UPDATE OF grupo_id, ativo ON users
  FOR EACH ROW WHEN (OLD.grupo_id IS DISTINCT FROM NEW.grupo_id OR OLD.ativo IS DISTINCT FROM NEW.ativo)
  EXECUTE FUNCTION app_acesso_users_sobe();

-- Lojas da pessoa: incluir, tirar ou mover o vínculo sobe a versão de quem perdeu e de quem ganhou.
-- +goose StatementBegin
CREATE FUNCTION app_acesso_lojas_sobe() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF TG_OP IN ('UPDATE', 'DELETE') THEN
    UPDATE users SET acesso_versao = acesso_versao + 1 WHERE id = OLD.user_id AND tenant_id = OLD.tenant_id;
  END IF;
  IF TG_OP IN ('UPDATE', 'INSERT') THEN
    UPDATE users SET acesso_versao = acesso_versao + 1 WHERE id = NEW.user_id AND tenant_id = NEW.tenant_id;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER user_lojas_acesso_versao AFTER INSERT OR DELETE OR UPDATE OF loja_id, user_id ON user_lojas
  FOR EACH ROW EXECUTE FUNCTION app_acesso_lojas_sobe();

SELECT app_fk_tenant();

-- +goose Down
DROP TRIGGER user_lojas_acesso_versao ON user_lojas;
DROP FUNCTION app_acesso_lojas_sobe();
DROP TRIGGER users_acesso_versao ON users;
DROP FUNCTION app_acesso_users_sobe();
DROP TRIGGER grupos_acesso_politica_perm ON grupos_acesso;
DROP TRIGGER grupos_acesso_politica ON grupos_acesso;
DROP FUNCTION app_politica_sobe();
DROP POLICY sys_ler ON tenant_config;
REVOKE SELECT (tenant_id, politica_versao) ON tenant_config FROM nitrous_sys;
DROP TABLE acesso_config;
ALTER TABLE users DROP COLUMN acesso_versao;
ALTER TABLE tenant_config DROP COLUMN politica_versao;
