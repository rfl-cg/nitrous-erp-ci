-- +goose Up
-- PERM-28 (Permissões v2, docs/modulos/permissoes-v2.md §21): detecção de anomalias com linha de base por pessoa. O número é 1682 (a especificação
-- diz 0626; a faixa do pacote auditoria é 1680-1689). DESLIGADA por padrão: sem linha ativa em anomalias_config nenhuma rotina avalia nada e
-- nenhum alerta novo nasce.
CREATE TABLE anomalias_config (
  tenant_id      uuid        PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  ativa          boolean     NOT NULL DEFAULT false,
  limites        jsonb       NOT NULL DEFAULT '{}', -- só as chaves conhecidas (LimitesAnomalia)
  atualizado_em  timestamptz NOT NULL DEFAULT now(),
  atualizado_por uuid        -- sem FK de propósito: a pessoa pode ser excluída depois
);
ALTER TABLE anomalias_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE anomalias_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON anomalias_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE ON anomalias_config TO nitrous_app;
-- A rotina (nitrous_sys, sem empresa) só precisa saber quais empresas ligaram.
GRANT SELECT (tenant_id, ativa, atualizado_em) ON anomalias_config TO nitrous_sys;
CREATE POLICY sys_ler ON anomalias_config FOR SELECT TO nitrous_sys USING (ativa);

-- Linha de base por pessoa, recalculada à noite sobre os últimos 30 dias da trilha de acesso (média, desvio e p95 diários; e a grade de
-- horários em que a pessoa já trabalhou: 168 posições, domingo 0h = posição 0).
CREATE TABLE anomalias_base (
  tenant_id     uuid        NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  usuario_id    uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  metrica       text        NOT NULL CHECK (metrica IN ('exportacao_dia', 'horarios')),
  media         numeric(20,2) NOT NULL DEFAULT 0,
  desvio        numeric(20,2) NOT NULL DEFAULT 0,
  p95           numeric(20,2) NOT NULL DEFAULT 0,
  amostras      int         NOT NULL DEFAULT 0,
  grade         text CHECK (grade IS NULL OR grade ~ '^[01]{168}$'),
  calculada_em  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, usuario_id, metrica)
);
ALTER TABLE anomalias_base ENABLE ROW LEVEL SECURITY;
ALTER TABLE anomalias_base FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON anomalias_base USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON anomalias_base TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE anomalias_base;
DROP TABLE anomalias_config;
