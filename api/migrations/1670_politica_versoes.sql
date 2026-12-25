-- +goose Up
-- PERM-24 (Permissões v2, docs/modulos/permissoes-v2.md §24.1): rascunho de política por administrador, versões publicadas (com o diff e o
-- encadeamento por hash) e a publicação a quatro mãos opcional. O número é 1670 (a especificação diz 0622). Nada muda de comportamento:
-- ninguém tem rascunho, não há versão publicada e a empresa nasce com a publicação a quatro mãos desligada; o PUT direto do grupo segue igual.

-- Cada publicação (ou restauração) é uma linha só de inserção: o histórico nunca se apaga nem se reescreve. «hash» encadeia a anterior
-- (sha256 de hash_anterior, versão e snapshot): quem editar uma linha no banco quebra a cadeia.
CREATE TABLE politica_versoes (
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  versao          bigint NOT NULL CHECK (versao > 0),
  snapshot        jsonb NOT NULL,
  diff            jsonb NOT NULL,
  motivo          text CHECK (motivo IS NULL OR char_length(motivo) <= 500),
  autor_id        uuid NOT NULL, -- sem FK de propósito: a pessoa pode ser excluída depois e o histórico fica
  revisor_id      uuid,          -- idem; só na publicação a quatro mãos
  publicada_em    timestamptz NOT NULL DEFAULT now(),
  restaura_versao bigint,
  hash            bytea NOT NULL CHECK (octet_length(hash) = 32),
  PRIMARY KEY (tenant_id, versao),
  FOREIGN KEY (tenant_id, restaura_versao) REFERENCES politica_versoes (tenant_id, versao)
);

-- O rascunho é de quem o escreve (um por administrador). «grupos» guarda o estado desejado de cada grupo editado e a versão do grupo
-- quando entrou no rascunho (base): se o grupo mudou depois, a publicação recusa em vez de pisar na edição de outra pessoa.
CREATE TABLE politica_rascunhos (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  autor_id        uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  grupos          jsonb NOT NULL DEFAULT '[]',
  estado          text NOT NULL DEFAULT 'rascunho' CHECK (estado IN ('rascunho', 'aguardando_revisao')),
  restaura_versao bigint,
  motivo          text CHECK (motivo IS NULL OR char_length(motivo) <= 500),
  criado_em       timestamptz NOT NULL DEFAULT now(),
  atualizado_em   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, autor_id)
);

-- Publicação a quatro mãos: com a opção ligada, quem escreveu o rascunho não o publica; outro administrador confirma.
ALTER TABLE tenant_config ADD COLUMN publicacao_quatro_maos boolean NOT NULL DEFAULT false;

ALTER TABLE politica_versoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE politica_versoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON politica_versoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT ON politica_versoes TO nitrous_app;
REVOKE UPDATE, DELETE, TRUNCATE ON politica_versoes FROM nitrous_app;
CREATE INDEX politica_versoes_restaura_idx ON politica_versoes (tenant_id, restaura_versao);

ALTER TABLE politica_rascunhos ENABLE ROW LEVEL SECURITY;
ALTER TABLE politica_rascunhos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON politica_rascunhos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON politica_rascunhos TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE tenant_config DROP COLUMN publicacao_quatro_maos;
DROP TABLE politica_rascunhos;
DROP TABLE politica_versoes;
