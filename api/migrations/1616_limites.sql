-- +goose Up
-- PERM-08 (Permissões v2, docs/modulos/permissoes-v2.md §5.4, §8.2 e §10): limites de valor por empresa, loja, grupo e pessoa. A tabela só guarda
-- valores; o catálogo de chaves, a direção (maior ou menor é mais permissivo) e a álgebra de combinação ficam em Go (platform/acesso/limites*.go).
-- O número é 1616 (a especificação diz 0606: a faixa 06xx da v2 foi deslocada para 16xx no porte para o lote 39). Nada muda de comportamento:
-- a empresa que não está em modo «ativo» (ou «sombra», só para comparar) no módulo da chave nunca lê esta tabela (regra 11, spec §25.3).
CREATE TABLE limites (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  -- quem recebe o limite: a empresa toda (sujeito_id = tenant_id), uma loja, um grupo de acesso ou uma pessoa. Sem FK de propósito (sujeito
  -- polimórfico): a pessoa, o grupo ou a loja excluídos deixam a linha órfã e sem efeito, e o editor a limpa.
  sujeito_tipo  text NOT NULL CHECK (sujeito_tipo IN ('empresa', 'loja', 'grupo', 'usuario')),
  sujeito_id    uuid NOT NULL,
  chave         text NOT NULL CHECK (chave ~ '^[a-z_]{2,30}\.[a-z_]{2,50}$'),
  -- «valor»: o limite de quem o recebe (grupo papel ou complemento, pessoa); «padrao»: vale quando nenhum grupo da pessoa define a chave
  -- (empresa, loja); «teto»: corta tudo que vem de baixo (empresa, loja, grupo de restrição).
  papel_regra   text NOT NULL DEFAULT 'valor' CHECK (papel_regra IN ('valor', 'padrao', 'teto')),
  -- faixas: livre até L; com aprovação até T; acima de T é negado. Nulo = sem limite naquela faixa. A direção da chave (max ou min) diz qual lado é mais permissivo.
  livre_ate     numeric(16,4) CHECK (livre_ate IS NULL OR livre_ate >= 0),
  teto          numeric(16,4) CHECK (teto IS NULL OR teto >= 0),
  niveis        jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(niveis) = 'array'),     -- aprovadores por faixa (PERM-13)
  lista_livre   uuid[],                                                                  -- limites de conjunto: tabelas, formas… (PERM-09)
  lista_aprovacao uuid[],
  vigencia      daterange,                                                               -- opcional (campanha, mês de promoção): fora dela a linha não vale
  -- «legado» é o espelho de funcionarios.desconto_max_pct e de alcada_regras, mantido por gatilho por uma versão (1617); só o gatilho o escreve.
  origem        text NOT NULL DEFAULT 'manual' CHECK (origem IN ('manual', 'legado')),
  por_id        uuid REFERENCES users(id),
  atualizado_em timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, sujeito_tipo, sujeito_id, chave, papel_regra),
  CHECK ((sujeito_tipo IN ('empresa', 'loja') AND papel_regra IN ('padrao', 'teto'))
      OR (sujeito_tipo = 'grupo' AND papel_regra IN ('valor', 'teto'))
      OR (sujeito_tipo = 'usuario' AND papel_regra = 'valor'))
);
CREATE INDEX limites_chave_idx ON limites (tenant_id, chave);
CREATE INDEX limites_sujeito_idx ON limites (tenant_id, sujeito_tipo, sujeito_id);

ALTER TABLE limites ENABLE ROW LEVEL SECURITY;
ALTER TABLE limites FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON limites USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON limites TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE limites;
