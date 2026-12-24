-- CV-09: respostas rápidas (modelos de resposta) da empresa, usadas na caixa de perguntas e mensagens dos canais.
-- +goose Up
CREATE TABLE mkt_respostas_rapidas (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  titulo     text NOT NULL CHECK (char_length(titulo) BETWEEN 1 AND 60),
  texto      text NOT NULL CHECK (char_length(texto) BETWEEN 1 AND 2000),
  ordem      int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mkt_respostas_rapidas_lista ON mkt_respostas_rapidas (tenant_id, ordem, created_at);
ALTER TABLE mkt_respostas_rapidas ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_respostas_rapidas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_respostas_rapidas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mkt_respostas_rapidas;
