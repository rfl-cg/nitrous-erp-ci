-- +goose Up
-- PERM-20 (Permissões v2, docs/modulos/permissoes-v2.md §16): aparelhos e regras de sessão. O número é 1624 (a especificação diz 0616:
-- a faixa 06xx da v2 foi deslocada para 16xx). Nada muda de comportamento: nenhuma linha de sessoes_politicas nasce, ninguém tem aparelho
-- bloqueado e ninguém é deslogado; as sessões abertas continuam sem aparelho até a próxima renovação.

-- O aparelho de uma pessoa: o hash do identificador aleatório guardado no navegador (cookie HttpOnly), nunca o identificador, o User-Agent
-- nem o IP inteiros. Um navegador sem o cookie (limpo, anônimo) é um aparelho novo.
CREATE TABLE sessoes_aparelhos (
  id              uuid PRIMARY KEY,
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  usuario_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  impressao       bytea NOT NULL CHECK (octet_length(impressao) = 32),
  rotulo          text CHECK (rotulo IS NULL OR char_length(rotulo) <= 60),
  ip_rede         text,
  criado_em       timestamptz NOT NULL DEFAULT now(),
  visto_em        timestamptz NOT NULL DEFAULT now(),
  confiavel_em    timestamptz,
  confiavel_por   uuid, -- sem FK de propósito (como acesso_config): a pessoa pode ser excluída depois
  bloqueado_em    timestamptz,
  bloqueado_por   uuid, -- idem
  bloqueio_motivo text CHECK (bloqueio_motivo IS NULL OR char_length(bloqueio_motivo) <= 500),
  UNIQUE (tenant_id, usuario_id, impressao)
);

-- Regras de sessão por grupo de acesso: sem linha = como sempre (sem limite de sessões e sem exigir aparelho confiável).
CREATE TABLE sessoes_politicas (
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  grupo_id        uuid NOT NULL REFERENCES grupos_acesso(id) ON DELETE CASCADE,
  sessoes_max     int CHECK (sessoes_max BETWEEN 1 AND 50),
  ao_exceder      text NOT NULL DEFAULT 'encerrar_antiga' CHECK (ao_exceder IN ('encerrar_antiga', 'recusar')),
  exige_confiavel boolean NOT NULL DEFAULT false,
  confiar_com_2fa boolean NOT NULL DEFAULT false,
  atualizado_em   timestamptz NOT NULL DEFAULT now(),
  atualizado_por  uuid,
  PRIMARY KEY (tenant_id, grupo_id)
);
CREATE INDEX sessoes_politicas_grupo_idx ON sessoes_politicas (grupo_id);

-- A família de refresh tokens (a sessão) aponta o aparelho em que nasceu; a renovação herda.
ALTER TABLE refresh_tokens ADD COLUMN aparelho_id uuid REFERENCES sessoes_aparelhos(id) ON DELETE SET NULL;
CREATE INDEX refresh_tokens_aparelho ON refresh_tokens (tenant_id, aparelho_id) WHERE aparelho_id IS NOT NULL;

ALTER TABLE sessoes_aparelhos ENABLE ROW LEVEL SECURITY;
ALTER TABLE sessoes_aparelhos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sessoes_aparelhos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON sessoes_aparelhos TO nitrous_app;

ALTER TABLE sessoes_politicas ENABLE ROW LEVEL SECURITY;
ALTER TABLE sessoes_politicas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sessoes_politicas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON sessoes_politicas TO nitrous_app;

-- O login e a renovação rodam como nitrous_sys, ainda sem empresa. Em vez de uma policy sys_* que enxergue todas as empresas, o service
-- define app.tenant_id na transação antes de tocar nestas tabelas: a tenant_isolation vale também para o nitrous_sys.
GRANT SELECT, INSERT, UPDATE, DELETE ON sessoes_aparelhos TO nitrous_sys;
GRANT SELECT ON sessoes_politicas TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE refresh_tokens DROP COLUMN aparelho_id;
DROP TABLE sessoes_politicas;
DROP TABLE sessoes_aparelhos;
