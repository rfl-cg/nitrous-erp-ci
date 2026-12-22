-- +goose Up
-- PERM-02 (Permissões v2, docs/modulos/permissoes-v2.md §8.7, §25.3 e §28): modo sombra do motor de acesso. O motor calcula a decisão com a
-- configuração nova da empresa, aplica a compat e grava aqui, amostrado, o que teria mudado. Retenção de 30 dias pela rotina
-- «acesso-divergencias» do registro único (platform/retencao). Nada muda de comportamento: toda empresa segue em compat.

CREATE TABLE acesso_divergencias (
  id uuid PRIMARY KEY,
  tenant_id uuid NOT NULL REFERENCES tenants(id),
  modulo text NOT NULL,
  acao text NOT NULL,
  -- sem FK de propósito: a pessoa ou a chave pode ser excluída antes dos 30 dias, e a linha é só amostra
  sujeito_tipo text NOT NULL CHECK (sujeito_tipo IN ('usuario', 'chave_api', 'oauth', 'contador')),
  sujeito_id uuid,
  efeito_compat text NOT NULL CHECK (efeito_compat IN ('permitir', 'negar')),
  efeito_novo text NOT NULL CHECK (efeito_novo IN ('permitir', 'negar')),
  motivo text NOT NULL,
  criado_em timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX acesso_divergencias_empresa_idx ON acesso_divergencias (tenant_id, criado_em DESC);
CREATE INDEX acesso_divergencias_expurgo_idx ON acesso_divergencias (criado_em);

ALTER TABLE acesso_divergencias ENABLE ROW LEVEL SECURITY;
ALTER TABLE acesso_divergencias FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON acesso_divergencias USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT ON acesso_divergencias TO nitrous_app;

-- Retenção (nitrous_sys, entre empresas): só lê o id e a data, e só apaga o que passou de 30 dias (a rotina repete o prazo; o banco recusa o resto).
GRANT SELECT (id, criado_em), DELETE ON acesso_divergencias TO nitrous_sys;
CREATE POLICY sys_expurgo_ler ON acesso_divergencias FOR SELECT TO nitrous_sys USING (criado_em < now() - interval '30 days');
CREATE POLICY sys_expurgar ON acesso_divergencias FOR DELETE TO nitrous_sys USING (criado_em < now() - interval '30 days');

-- A consulta de sessão (nitrous_sys) lê o modo da empresa junto com as versões (1600): só tenant_id e modo.
GRANT SELECT (tenant_id, modo) ON acesso_config TO nitrous_sys;
CREATE POLICY sys_ler ON acesso_config FOR SELECT TO nitrous_sys USING (true);

-- Mudar o modo sobe a versão da política da empresa (a chave do cache do motor): a próxima requisição de qualquer pessoa já vale o modo novo,
-- «desligar» (voltar a compat) inclusive. Usa a função da 1600, que é SECURITY DEFINER e mexe só na linha da própria empresa.
CREATE TRIGGER acesso_config_modo_politica AFTER UPDATE OF modo ON acesso_config
  FOR EACH ROW WHEN (OLD.modo IS DISTINCT FROM NEW.modo) EXECUTE FUNCTION app_politica_sobe();
CREATE TRIGGER acesso_config_modo_politica_novo AFTER INSERT ON acesso_config
  FOR EACH ROW WHEN (NEW.modo <> '{}'::jsonb) EXECUTE FUNCTION app_politica_sobe();

SELECT app_fk_tenant();

-- +goose Down
DROP TRIGGER acesso_config_modo_politica_novo ON acesso_config;
DROP TRIGGER acesso_config_modo_politica ON acesso_config;
DROP POLICY sys_ler ON acesso_config;
REVOKE SELECT (tenant_id, modo) ON acesso_config FROM nitrous_sys;
DROP TABLE acesso_divergencias;
