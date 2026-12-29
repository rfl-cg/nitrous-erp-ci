-- +goose Up
-- PERM-05 (Permissões v2, docs/modulos/permissoes-v2.md §4.3, §8.1 e §9): escopo de registro por domínio («só os meus», «da minha equipe»,
-- «da loja», «da empresa»). O número é 1604 (a especificação diz 0604: a faixa 06xx da v2 foi deslocada para 16xx no porte para o lote 39).
-- Nada muda de comportamento: a empresa que não está em modo «ativo» (ou «sombra», só para comparar) no módulo do domínio nunca lê esta tabela,
-- e sem linha o escopo continua o de hoje (nível «loja»). Os índices de dono (pedidos e pessoas por vendedor) já existem: 1415 e 1482.

CREATE TABLE escopos_registro (
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  -- quem recebe a regra: a empresa toda (sujeito_id = tenant_id), uma loja, um grupo de acesso ou uma pessoa. Sem FK de propósito
  -- (sujeito polimórfico): a pessoa ou o grupo excluído deixa a linha órfã e sem efeito, e o editor a limpa.
  sujeito_tipo text NOT NULL CHECK (sujeito_tipo IN ('empresa', 'loja', 'grupo', 'usuario')),
  sujeito_id   uuid NOT NULL,
  dominio      text NOT NULL CHECK (dominio ~ '^[a-z_]{2,40}$'),
  operacao     text NOT NULL DEFAULT '*' CHECK (operacao IN ('*', 'ver', 'editar', 'excluir')),
  nivel        text NOT NULL CHECK (nivel IN ('nada', 'proprio', 'equipe', 'loja', 'empresa')),
  -- «concede» soma (vale o nível mais amplo entre grupo e pessoa); «teto» corta (vale o mais estreito entre empresa, grupo e pessoa).
  papel_regra  text NOT NULL DEFAULT 'concede' CHECK (papel_regra IN ('concede', 'teto')),
  PRIMARY KEY (tenant_id, sujeito_tipo, sujeito_id, dominio, operacao, papel_regra)
);

ALTER TABLE escopos_registro ENABLE ROW LEVEL SECURITY;
ALTER TABLE escopos_registro FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON escopos_registro USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON escopos_registro TO nitrous_app;

-- Mudar qualquer regra sobe a versão da política da empresa (a chave do cache do motor, 1600): a próxima requisição de todos já vale a nova.
CREATE TRIGGER escopos_registro_politica AFTER INSERT OR UPDATE OR DELETE ON escopos_registro
  FOR EACH ROW EXECUTE FUNCTION app_politica_sobe();

SELECT app_fk_tenant();

-- +goose Down
DROP TRIGGER escopos_registro_politica ON escopos_registro;
DROP TABLE escopos_registro;
