-- +goose Up
-- FIN-08: orçamento de despesas. Uma linha por (ano, loja ou todas, categoria do plano de contas) com a ação ao estourar
-- (só mostrar, avisar, parar) e 12 valores mensais em centavos. loja_id nulo = orçamento geral, de todas as lojas.
CREATE TABLE orcamentos_despesa (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  ano          smallint NOT NULL CHECK (ano BETWEEN 2000 AND 2100),
  loja_id      uuid REFERENCES lojas(id),
  categoria_id uuid NOT NULL REFERENCES plano_contas(id),
  acao         text NOT NULL DEFAULT 'avisar' CHECK (acao IN ('mostrar', 'avisar', 'parar')),
  observacao   text NOT NULL DEFAULT '' CHECK (char_length(observacao) <= 500),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX orcamentos_despesa_uq ON orcamentos_despesa (tenant_id, ano, coalesce(loja_id, '00000000-0000-0000-0000-000000000000'::uuid), categoria_id);
CREATE INDEX orcamentos_despesa_cat_idx ON orcamentos_despesa (tenant_id, categoria_id, ano);

CREATE TABLE orcamentos_despesa_meses (
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  orcamento_id   uuid NOT NULL REFERENCES orcamentos_despesa(id) ON DELETE CASCADE,
  mes            smallint NOT NULL CHECK (mes BETWEEN 1 AND 12),
  valor_centavos bigint NOT NULL DEFAULT 0 CHECK (valor_centavos >= 0),
  PRIMARY KEY (orcamento_id, mes)
);

ALTER TABLE orcamentos_despesa ENABLE ROW LEVEL SECURITY;
ALTER TABLE orcamentos_despesa FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON orcamentos_despesa USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE orcamentos_despesa_meses ENABLE ROW LEVEL SECURITY;
ALTER TABLE orcamentos_despesa_meses FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON orcamentos_despesa_meses USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON orcamentos_despesa, orcamentos_despesa_meses TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE orcamentos_despesa_meses;
DROP TABLE orcamentos_despesa;
