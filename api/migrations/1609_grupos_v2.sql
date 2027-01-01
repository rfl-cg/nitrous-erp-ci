-- +goose Up
-- PERM-22 (Permissões v2, docs/modulos/permissoes-v2.md §5.2, §8.1 e §25.2): tipos de grupo (papel, complemento, restrição), negações,
-- grupos adicionais por pessoa com vigência e ajustes individuais tri-estado (herda = sem linha, liga, desliga). O número é 1609 (a
-- especificação diz 0602: a faixa 06xx da v2 foi deslocada para 16xx). Nada muda de comportamento: todo grupo existente nasce «papel»
-- sem negações, ninguém tem grupo adicional nem ajuste, e o motor só lê estas tabelas na empresa que tiver módulo em sombra ou ativo.

ALTER TABLE grupos_acesso
  ADD COLUMN tipo      text   NOT NULL DEFAULT 'papel' CHECK (tipo IN ('papel', 'complemento', 'restricao')),
  ADD COLUMN negadas   text[] NOT NULL DEFAULT '{}',
  ADD COLUMN descricao text   CHECK (descricao IS NULL OR char_length(descricao) <= 300),
  -- «Não se nega tudo» (invariante 6, §5.6): para travar uma pessoa, desativa-se a pessoa. Grupo de restrição só nega.
  ADD CONSTRAINT grupos_acesso_negadas_sem_curinga CHECK (NOT ('*' = ANY (negadas))),
  ADD CONSTRAINT grupos_acesso_restricao_so_nega CHECK (tipo <> 'restricao' OR cardinality(permissoes) = 0);

-- Grupos adicionais da pessoa (o principal continua em users.grupo_id). A vigência é opcional nas duas pontas.
CREATE TABLE usuario_grupos (
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  usuario_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  grupo_id      uuid NOT NULL REFERENCES grupos_acesso(id) ON DELETE CASCADE,
  valido_de     timestamptz,
  valido_ate    timestamptz,
  concedido_por uuid REFERENCES users(id),
  motivo        text CHECK (motivo IS NULL OR char_length(motivo) <= 300),
  criado_em     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (usuario_id, grupo_id),
  CHECK (valido_de IS NULL OR valido_ate IS NULL OR valido_de < valido_ate)
);
CREATE INDEX usuario_grupos_grupo_idx ON usuario_grupos (tenant_id, grupo_id);

-- Ajuste individual por ação: «liga» (concede, inclusive contra a negação de um grupo papel) ou «desliga» (nega). «Herda» é não ter linha.
CREATE TABLE usuario_ajustes (
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  usuario_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  acao       text NOT NULL CHECK (acao <> '*' AND char_length(acao) BETWEEN 3 AND 120),
  efeito     text NOT NULL CHECK (efeito IN ('liga', 'desliga')),
  motivo     text NOT NULL CHECK (char_length(btrim(motivo)) BETWEEN 3 AND 300),
  por_id     uuid NOT NULL REFERENCES users(id),
  criado_em  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (usuario_id, acao)
);
CREATE INDEX usuario_ajustes_tenant_idx ON usuario_ajustes (tenant_id, usuario_id);

ALTER TABLE usuario_grupos ENABLE ROW LEVEL SECURITY;
ALTER TABLE usuario_grupos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON usuario_grupos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE usuario_ajustes ENABLE ROW LEVEL SECURITY;
ALTER TABLE usuario_ajustes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON usuario_ajustes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- A consulta de sessão (nitrous_sys, sem empresa) lê as camadas da pessoa junto com o grupo principal: só leitura, só as colunas que o motor usa.
GRANT SELECT (tipo, negadas, nome) ON grupos_acesso TO nitrous_sys;
GRANT SELECT (tenant_id, usuario_id, grupo_id, valido_de, valido_ate) ON usuario_grupos TO nitrous_sys;
GRANT SELECT (tenant_id, usuario_id, acao, efeito) ON usuario_ajustes TO nitrous_sys;
CREATE POLICY sys_ler ON usuario_grupos FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_ler ON usuario_ajustes FOR SELECT TO nitrous_sys USING (true);

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE usuario_ajustes;
DROP TABLE usuario_grupos;
ALTER TABLE grupos_acesso
  DROP CONSTRAINT grupos_acesso_restricao_so_nega,
  DROP CONSTRAINT grupos_acesso_negadas_sem_curinga,
  DROP COLUMN descricao, DROP COLUMN negadas, DROP COLUMN tipo;
