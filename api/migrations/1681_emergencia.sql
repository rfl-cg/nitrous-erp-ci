-- +goose Up
-- PERM-26 (Permissões v2, docs/modulos/permissoes-v2.md §19): acesso de emergência (break-glass). O número é 1681 (a especificação diz 0620;
-- a faixa do pacote auditoria é 1680-1689). Nada muda para quem não usa: nenhuma linha nasce sozinha, ninguém entra em emergência sem o
-- motivo e o código do aplicativo autenticador, e a empresa sem linha em acesso_emergencia_config usa 60 minutos e só o dono.
--
-- Decisões:
--  * Quem está em emergência é lido na MESMA consulta da sessão (users.emergencia_id/emergencia_ate): nenhuma requisição ganha uma ida
--    ao banco. O vencimento é por relógio (emergencia_ate); a rotina só limpa a coluna, monta o relatório e avisa.
--  * O motivo digitado mora aqui (texto livre, 20 a 500 letras). A trilha de acesso (acesso_log) nunca guarda texto digitado: lá só o código.
--  * A revisão é de OUTRA pessoa que administra (a regra fica no service); o prazo é de 7 dias depois do início.
ALTER TABLE users ADD COLUMN emergencia_id uuid, ADD COLUMN emergencia_ate timestamptz;

CREATE TABLE acesso_emergencia (
  id            uuid        PRIMARY KEY,
  tenant_id     uuid        NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  usuario_id    uuid        NOT NULL REFERENCES users(id),
  motivo        text        NOT NULL CHECK (char_length(motivo) BETWEEN 20 AND 500),
  inicio        timestamptz NOT NULL DEFAULT now(),
  fim_previsto  timestamptz NOT NULL,
  encerrado_em  timestamptz,
  encerrado_por text CHECK (encerrado_por IN ('pessoa', 'prazo')),
  revisar_ate   timestamptz NOT NULL,
  revisado_por  uuid,        -- sem FK de propósito: a pessoa pode ser excluída depois
  revisado_em   timestamptz,
  revisao       text CHECK (revisao IS NULL OR char_length(revisao) BETWEEN 20 AND 1000),
  relatorio     jsonb,
  CHECK (fim_previsto > inicio),
  CHECK ((revisado_em IS NULL) = (revisado_por IS NULL))
);
CREATE INDEX acesso_emergencia_usuario ON acesso_emergencia (tenant_id, usuario_id, inicio DESC);
CREATE INDEX acesso_emergencia_pendente ON acesso_emergencia (revisar_ate) WHERE revisado_em IS NULL AND encerrado_em IS NOT NULL;

ALTER TABLE acesso_emergencia ENABLE ROW LEVEL SECURITY;
ALTER TABLE acesso_emergencia FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON acesso_emergencia USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE ON acesso_emergencia TO nitrous_app;
-- A rotina de revisões atrasadas (nitrous_sys, sem empresa) só enxerga o que precisa para saber de quem cobrar.
GRANT SELECT (id, tenant_id, usuario_id, revisar_ate, revisado_em, encerrado_em) ON acesso_emergencia TO nitrous_sys;
CREATE POLICY sys_ler ON acesso_emergencia FOR SELECT TO nitrous_sys USING (true);

-- Quem pode usar a emergência além do dono (no máximo 3) e quanto ela dura (15 a 240 minutos; sem linha valem só o dono e 60).
CREATE TABLE acesso_emergencia_config (
  tenant_id      uuid        PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  duracao_min    int         NOT NULL DEFAULT 60 CHECK (duracao_min BETWEEN 15 AND 240),
  pessoas        uuid[]      NOT NULL DEFAULT '{}' CHECK (cardinality(pessoas) <= 3),
  atualizado_em  timestamptz NOT NULL DEFAULT now(),
  atualizado_por uuid
);
ALTER TABLE acesso_emergencia_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE acesso_emergencia_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON acesso_emergencia_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE ON acesso_emergencia_config TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE acesso_emergencia_config;
DROP TABLE acesso_emergencia;
ALTER TABLE users DROP COLUMN emergencia_id, DROP COLUMN emergencia_ate;
