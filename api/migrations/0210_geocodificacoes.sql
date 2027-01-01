-- +goose Up
-- LX-05: cache de geocodificação (Nominatim). O serviço público pede cache e no máximo 1 consulta por segundo: cada endereço
-- é consultado uma vez e a resposta (achou ou não) fica guardada por empresa. A consulta é o endereço normalizado; nada além dele.
CREATE TABLE geocodificacoes (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  hash        text NOT NULL,              -- SHA-256 do endereço normalizado
  achou       boolean NOT NULL,
  lat         numeric(9,6),
  lng         numeric(9,6),
  provedor    text NOT NULL DEFAULT '',
  consultado_em timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, hash),
  CHECK (NOT achou OR (lat IS NOT NULL AND lng IS NOT NULL))
);
ALTER TABLE geocodificacoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE geocodificacoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON geocodificacoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE geocodificacoes;
