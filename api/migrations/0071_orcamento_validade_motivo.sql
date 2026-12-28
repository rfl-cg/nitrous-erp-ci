-- OE-04: orçamento com validade em data (o texto livre "10 dias" continua) e motivo de perda escolhido numa lista da empresa.
-- Orçamento antigo continua igual: as duas colunas novas são opcionais.

-- +goose Up
CREATE TABLE motivos_perda (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  ordem       int NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);
ALTER TABLE motivos_perda ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON motivos_perda USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON motivos_perda TO nitrous_app;

ALTER TABLE pedidos
  ADD COLUMN validade_ate date,
  ADD COLUMN motivo_perda_id uuid REFERENCES motivos_perda(id);
CREATE INDEX pedidos_validade_idx ON pedidos (tenant_id, validade_ate) WHERE validade_ate IS NOT NULL AND deleted_at IS NULL;

SELECT app_fk_tenant();

-- +goose Down
DROP INDEX pedidos_validade_idx;
ALTER TABLE pedidos DROP COLUMN motivo_perda_id, DROP COLUMN validade_ate;
DROP TABLE motivos_perda;
