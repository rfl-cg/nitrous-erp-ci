-- +goose Up
CREATE TABLE mk_eventos (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  envio_id uuid NOT NULL REFERENCES mk_envios(id),
  tipo text NOT NULL,
  url text NOT NULL DEFAULT '',
  ocorrido_em timestamptz NOT NULL,
  payload jsonb NOT NULL DEFAULT '{}',
  UNIQUE (envio_id,tipo,ocorrido_em,url)
);
CREATE INDEX mk_eventos_expurgo ON mk_eventos (ocorrido_em);
ALTER TABLE mk_eventos ENABLE ROW LEVEL SECURITY;
ALTER TABLE mk_eventos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mk_eventos USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());
GRANT SELECT (ocorrido_em), DELETE ON mk_eventos TO nitrous_sys;
CREATE POLICY sys_mk_eventos_ler ON mk_eventos FOR SELECT TO nitrous_sys USING (ocorrido_em < now() - interval '180 days');
CREATE POLICY sys_mk_eventos_expurgar ON mk_eventos FOR DELETE TO nitrous_sys USING (ocorrido_em < now() - interval '180 days');

ALTER TABLE mk_campanhas ADD COLUMN funil jsonb NOT NULL DEFAULT '{}';
ALTER TABLE mk_campanhas ADD COLUMN nao_abriu_de uuid REFERENCES mk_campanhas(id);
ALTER TABLE mk_bloqueios ADD COLUMN campanha_id uuid REFERENCES mk_campanhas(id) ON DELETE SET NULL;

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE mk_bloqueios DROP COLUMN campanha_id;
ALTER TABLE mk_campanhas DROP COLUMN funil;
ALTER TABLE mk_campanhas DROP COLUMN nao_abriu_de;
DROP TABLE mk_eventos;
