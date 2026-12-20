-- +goose Up
-- CRM-G09: histórico de etapas das oportunidades (uma linha por passagem). Os relatórios de conversão e de tempo por etapa
-- leem daqui, e não do registro de auditoria (que a limpeza apaga depois de 6 meses).
CREATE TABLE crm_oport_historico (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  oportunidade_id uuid NOT NULL REFERENCES crm_oportunidades(id) ON DELETE CASCADE,
  etapa_id        uuid NOT NULL REFERENCES crm_oport_etapas(id),
  entrou_em       timestamptz NOT NULL DEFAULT now(),
  saiu_em         timestamptz,
  CHECK (saiu_em IS NULL OR saiu_em >= entrou_em)
);
CREATE INDEX crm_oport_historico_oport_idx ON crm_oport_historico (tenant_id, oportunidade_id, entrou_em);
CREATE INDEX crm_oport_historico_etapa_idx ON crm_oport_historico (tenant_id, etapa_id); -- serve à FK composta da etapa
CREATE UNIQUE INDEX crm_oport_historico_atual_uq ON crm_oport_historico (oportunidade_id) WHERE saiu_em IS NULL;

ALTER TABLE crm_oport_historico ENABLE ROW LEVEL SECURITY;
ALTER TABLE crm_oport_historico FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON crm_oport_historico USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- Carga inicial (melhor esforço): a etapa de origem do primeiro «mover» da auditoria vale desde a criação; cada «mover» abre a
-- etapa de destino (casada pelo nome da etapa). Quem nunca foi movida entra na etapa atual desde a criação.
WITH ev AS (
  SELECT a.tenant_id, a.entidade_id oid, a.created_at t, a.dados->>'de' de, a.dados->>'para' para
  FROM audit_log a WHERE a.entidade = 'crm_oportunidades' AND a.acao = 'mover' AND a.entidade_id IS NOT NULL
),
seg AS (
  SELECT o.tenant_id, o.id oid, coalesce(pm.de, cur.nome) etapa, o.created_at ini, pm.t fim
  FROM crm_oportunidades o JOIN crm_oport_etapas cur ON cur.id = o.etapa_id
  LEFT JOIN LATERAL (SELECT ev.de, ev.t FROM ev WHERE ev.oid = o.id AND ev.tenant_id = o.tenant_id ORDER BY ev.t LIMIT 1) pm ON true
  UNION ALL
  SELECT tenant_id, oid, para, t, lead(t) OVER (PARTITION BY oid ORDER BY t) FROM ev
)
INSERT INTO crm_oport_historico (tenant_id, oportunidade_id, etapa_id, entrou_em, saiu_em)
SELECT s.tenant_id, s.oid, e.id, s.ini, s.fim
FROM seg s JOIN crm_oportunidades o ON o.id = s.oid JOIN crm_oport_etapas e ON e.tenant_id = s.tenant_id AND e.nome = s.etapa
WHERE s.fim IS NULL OR s.fim >= s.ini;

-- a passagem aberta de cada oportunidade é a etapa atual (garante uma só linha aberta por oportunidade)
UPDATE crm_oport_historico h SET saiu_em = h.entrou_em
WHERE h.saiu_em IS NULL AND EXISTS (SELECT 1 FROM crm_oport_historico x WHERE x.oportunidade_id = h.oportunidade_id AND x.saiu_em IS NULL AND x.entrou_em > h.entrou_em);
INSERT INTO crm_oport_historico (tenant_id, oportunidade_id, etapa_id, entrou_em)
SELECT o.tenant_id, o.id, o.etapa_id, o.created_at FROM crm_oportunidades o
WHERE NOT EXISTS (SELECT 1 FROM crm_oport_historico h WHERE h.oportunidade_id = o.id);

-- +goose Down
DROP TABLE crm_oport_historico;
