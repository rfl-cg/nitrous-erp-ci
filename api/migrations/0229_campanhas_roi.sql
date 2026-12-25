-- +goose Up
CREATE TABLE roi_campanhas (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome text NOT NULL CHECK (char_length(nome) BETWEEN 1 AND 100),
  canal text NOT NULL CHECK (char_length(canal) BETWEEN 1 AND 80),
  inicio date NOT NULL,
  fim date NOT NULL CHECK (fim >= inicio),
  ativo boolean NOT NULL DEFAULT true,
  observacoes text NOT NULL DEFAULT '',
  email_campanha_id uuid REFERENCES mk_campanhas(id),
  versao integer NOT NULL DEFAULT 1,
  UNIQUE (tenant_id, email_campanha_id)
);
CREATE TABLE roi_campanha_custos (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  campanha_id uuid NOT NULL REFERENCES roi_campanhas(id) ON DELETE CASCADE,
  data date NOT NULL,
  descricao text NOT NULL CHECK (char_length(descricao) BETWEEN 1 AND 200),
  valor numeric(14,2),
  lancamento_id uuid REFERENCES lancamentos(id),
  CHECK ((lancamento_id IS NULL AND valor IS NOT NULL AND valor > 0)
      OR (lancamento_id IS NOT NULL AND valor IS NULL)),
  UNIQUE (tenant_id, lancamento_id)
);
CREATE INDEX roi_campanha_custos_campanha ON roi_campanha_custos (tenant_id, campanha_id, data);
ALTER TABLE roi_campanhas ENABLE ROW LEVEL SECURITY;
ALTER TABLE roi_campanhas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON roi_campanhas USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());
ALTER TABLE roi_campanha_custos ENABLE ROW LEVEL SECURITY;
ALTER TABLE roi_campanha_custos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON roi_campanha_custos USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());

ALTER TABLE pedidos ADD COLUMN campanha_roi_id uuid REFERENCES roi_campanhas(id);
CREATE INDEX pedidos_campanha_roi ON pedidos (tenant_id, campanha_roi_id) WHERE campanha_roi_id IS NOT NULL;
SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE pedidos DROP COLUMN campanha_roi_id;
DROP TABLE roi_campanha_custos;
DROP TABLE roi_campanhas;
