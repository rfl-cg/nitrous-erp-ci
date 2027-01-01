-- +goose Up
CREATE TABLE prospeccao_eventos (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  prospeccao_id uuid NOT NULL REFERENCES prospeccoes(id) ON DELETE CASCADE,
  ator_id uuid,
  tipo text NOT NULL CHECK (tipo IN ('criada', 'visita', 'sem_interesse', 'reaberta', 'encaminhada', 'convertida')),
  recado text NOT NULL DEFAULT '',
  em timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX prospeccao_eventos_historico_idx ON prospeccao_eventos (tenant_id, prospeccao_id, em DESC);
ALTER TABLE prospeccao_eventos ENABLE ROW LEVEL SECURITY;
ALTER TABLE prospeccao_eventos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON prospeccao_eventos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
SELECT app_fk_tenant();

-- +goose Down
DROP TABLE prospeccao_eventos;
