-- +goose Up
CREATE TABLE prospeccoes (
  id uuid PRIMARY KEY,
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id uuid NOT NULL REFERENCES lojas(id),
  criado_por uuid,
  nome text NOT NULL CHECK (length(nome) BETWEEN 1 AND 160),
  telefone text NOT NULL DEFAULT '',
  porte text NOT NULL CHECK (porte IN ('P', 'M', 'G')),
  ramo text NOT NULL DEFAULT '',
  endereco text NOT NULL DEFAULT '',
  bairro text NOT NULL DEFAULT '',
  lat numeric(9,6) NOT NULL CHECK (lat BETWEEN -90 AND 90),
  lng numeric(9,6) NOT NULL CHECK (lng BETWEEN -180 AND 180),
  foto bytea NOT NULL CHECK (octet_length(foto) BETWEEN 3 AND 409600),
  vendedor_id uuid REFERENCES funcionarios(id),
  cliente_id uuid REFERENCES pessoas(id),
  rota_id uuid REFERENCES rotas_visita(id),
  sem_interesse boolean NOT NULL DEFAULT false,
  visitado_em timestamptz,
  criado_em timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX prospeccoes_pontos_idx ON prospeccoes (tenant_id, lat, lng);
CREATE INDEX prospeccoes_rota_idx ON prospeccoes (tenant_id, rota_id);
ALTER TABLE prospeccoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE prospeccoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON prospeccoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
SELECT app_fk_tenant();

-- +goose Down
DROP TABLE prospeccoes;
