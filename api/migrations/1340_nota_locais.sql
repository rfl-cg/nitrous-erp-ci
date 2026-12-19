-- X-39 (NT 2026.007 v1.11): locais de retirada e de entrega da NF-e com CNPJ/CPF e IE próprios (grupos retirada e entrega do XSD 4.00).
-- Uma linha por nota e tipo; sem linha = a nota não gera o grupo (o comportamento de sempre).

-- +goose Up
CREATE TABLE nota_locais (
  tenant_id        uuid NOT NULL REFERENCES tenants(id),
  nota_id          uuid NOT NULL REFERENCES notas_fiscais(id) ON DELETE CASCADE,
  tipo             text NOT NULL CHECK (tipo IN ('retirada', 'entrega')),
  documento        text NOT NULL CHECK (length(documento) IN (11, 14)),
  nome             text NOT NULL DEFAULT '',
  ie               text NOT NULL DEFAULT '',
  email            text NOT NULL DEFAULT '',
  cep              text NOT NULL DEFAULT '',
  logradouro       text NOT NULL DEFAULT '',
  numero           text NOT NULL DEFAULT '',
  complemento      text NOT NULL DEFAULT '',
  bairro           text NOT NULL DEFAULT '',
  cidade           text NOT NULL DEFAULT '',
  codigo_municipio text NOT NULL DEFAULT '',
  uf               text NOT NULL DEFAULT '',
  telefone         text NOT NULL DEFAULT '',
  PRIMARY KEY (nota_id, tipo)
);
CREATE INDEX nota_locais_tenant_idx ON nota_locais (tenant_id, nota_id);

ALTER TABLE nota_locais ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON nota_locais USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE nota_locais;
