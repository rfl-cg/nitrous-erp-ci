-- +goose Up
-- PERM-17 (Permissões v2, docs/modulos/permissoes-v2.md §8.4 e §13): o modo de cada classe de campo sensível por empresa, grupo e pessoa.
-- A tabela só guarda o modo; o catálogo de classes e a combinação ficam em Go (platform/acesso/campos.go). O número é 1621 (a
-- especificação diz 0612; 1620, do PERM-19, chega antes à produção e o goose recusa número menor). Nada muda de comportamento: a
-- empresa que não está em modo «ativo» (ou «sombra») no módulo da classe nunca lê esta tabela (regra 11, spec §25.3).
CREATE TABLE politica_campos (
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  -- empresa (sujeito_id = tenant_id), grupo de acesso ou pessoa. Sem FK de propósito (sujeito polimórfico): grupo ou pessoa excluídos
  -- deixam a linha sem efeito, e o editor a limpa.
  sujeito_tipo  text NOT NULL CHECK (sujeito_tipo IN ('empresa', 'grupo', 'usuario')),
  sujeito_id    uuid NOT NULL,
  classe        text NOT NULL CHECK (classe ~ '^[a-z_]{2,30}$'),
  modo          text NOT NULL CHECK (modo IN ('ver', 'revelar', 'mascarar', 'ocultar')),
  por_id        uuid REFERENCES users(id),
  atualizado_em timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, sujeito_tipo, sujeito_id, classe)
);

ALTER TABLE politica_campos ENABLE ROW LEVEL SECURITY;
ALTER TABLE politica_campos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON politica_campos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON politica_campos TO nitrous_app;

-- A consulta de sessão (nitrous_sys, sem empresa) lê as regras junto com as camadas da pessoa: só leitura, só as colunas que o motor usa.
GRANT SELECT (tenant_id, sujeito_tipo, sujeito_id, classe, modo) ON politica_campos TO nitrous_sys;
CREATE POLICY sys_ler ON politica_campos FOR SELECT TO nitrous_sys USING (true);

-- Mudou um modo: sobe a versão da política da empresa e o que estava em cache deixa de valer (função da 1600).
CREATE TRIGGER politica_campos_versao AFTER INSERT OR UPDATE OR DELETE ON politica_campos
  FOR EACH ROW EXECUTE FUNCTION app_politica_sobe();

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE politica_campos;
