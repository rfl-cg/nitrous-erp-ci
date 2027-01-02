-- +goose Up
-- PERM-19 (Permissões v2, docs/modulos/permissoes-v2.md §8.4 e §14): ações perigosas e confirmação reforçada (step-up). O número é 1620
-- (a especificação diz 0614: a faixa 06xx da v2 foi deslocada para 16xx no porte para o lote 39).
-- Nada muda de comportamento: nenhuma linha de acoes_confirmacao nasce, e o motor só lê esta tabela quando o módulo da ação está em
-- modo «ativo» (ou «sombra», que só registra a diferença) em acesso_config.

-- Que ações a empresa protege, com que método e por quanto tempo a prova vale para a mesma ação (janela_min = 0: só aquela requisição).
CREATE TABLE acoes_confirmacao (
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  acao           text NOT NULL CHECK (char_length(acao) BETWEEN 3 AND 120),
  metodo         text NOT NULL CHECK (metodo IN ('senha', 'codigo', 'app', 'segunda_pessoa')),
  -- A especificação sugere 5; o padrão aqui é 0 porque a prova não pode virar um «modo sudo» sem a empresa pedir (§14.2).
  janela_min     int NOT NULL DEFAULT 0 CHECK (janela_min BETWEEN 0 AND 60),
  atualizado_em  timestamptz NOT NULL DEFAULT now(),
  atualizado_por uuid, -- sem FK de propósito (como acesso_config): a pessoa pode ser excluída depois
  PRIMARY KEY (tenant_id, acao)
);

-- O desafio: vinculado a (pessoa, sessão, ação, alvo, argumentos). Só vira prova depois do código certo (provado_em) e só vale uma vez (usado_em).
-- A prova entregue à pessoa é opaca; aqui fica só o hash dela.
CREATE TABLE stepup_desafios (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  usuario_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  familia_sessao uuid NOT NULL,
  acao           text NOT NULL,
  recurso_id     uuid,
  args_hash      bytea,
  metodo         text NOT NULL CHECK (metodo IN ('senha', 'codigo', 'app', 'segunda_pessoa')),
  janela_min     int NOT NULL DEFAULT 0 CHECK (janela_min BETWEEN 0 AND 60),
  criado_em      timestamptz NOT NULL DEFAULT now(),
  expira_em      timestamptz NOT NULL,
  provado_em     timestamptz,
  prova_hash     bytea,
  usado_em       timestamptz,
  tentativas     int NOT NULL DEFAULT 0 CHECK (tentativas >= 0)
);
CREATE INDEX stepup_desafios_usuario_idx ON stepup_desafios (tenant_id, usuario_id, acao, criado_em DESC);
CREATE UNIQUE INDEX stepup_desafios_prova_uq ON stepup_desafios (prova_hash) WHERE prova_hash IS NOT NULL;
CREATE INDEX stepup_desafios_expira_idx ON stepup_desafios (tenant_id, expira_em);

ALTER TABLE acoes_confirmacao ENABLE ROW LEVEL SECURITY;
ALTER TABLE acoes_confirmacao FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON acoes_confirmacao USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON acoes_confirmacao TO nitrous_app;

ALTER TABLE stepup_desafios ENABLE ROW LEVEL SECURITY;
ALTER TABLE stepup_desafios FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON stepup_desafios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON stepup_desafios TO nitrous_app;

-- Mudar a configuração sobe a versão da política da empresa (a chave do cache das ações perigosas): a próxima requisição de qualquer
-- pessoa já vale a nova. Usa a função da 1600 (SECURITY DEFINER; mexe só na linha da própria empresa).
CREATE TRIGGER acoes_confirmacao_politica AFTER INSERT OR UPDATE OR DELETE ON acoes_confirmacao
  FOR EACH ROW EXECUTE FUNCTION app_politica_sobe();

SELECT app_fk_tenant();

-- +goose Down
DROP TRIGGER acoes_confirmacao_politica ON acoes_confirmacao;
DROP TABLE stepup_desafios;
DROP TABLE acoes_confirmacao;
