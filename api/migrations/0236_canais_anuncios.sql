-- CV-01: anúncios do canal ligados aos produtos do Nitrous (o vínculo em si é a CV-04; aqui só o modelo).
-- +goose Up
CREATE TABLE mkt_anuncios (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id      uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  ext_id        text NOT NULL,
  titulo        text NOT NULL DEFAULT '',
  permalink     text NOT NULL DEFAULT '',
  sku           text NOT NULL DEFAULT '',
  estado_canal  text NOT NULL DEFAULT '',
  preco_canal   numeric(14,2),
  qtd_canal     int,
  qtd_enviada   int,
  saude         text NOT NULL DEFAULT '',
  vinculo       text NOT NULL DEFAULT 'sem' CHECK (vinculo IN ('ok', 'sem', 'divergente')),
  item_id       uuid REFERENCES itens(id),
  bruto         jsonb NOT NULL DEFAULT '{}',
  visto_em      timestamptz NOT NULL DEFAULT now(),
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (conta_id, ext_id)
);
CREATE INDEX mkt_anuncios_item ON mkt_anuncios (tenant_id, item_id) WHERE item_id IS NOT NULL;
ALTER TABLE mkt_anuncios ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_anuncios FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_anuncios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE mkt_variacoes (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  anuncio_id       uuid NOT NULL REFERENCES mkt_anuncios(id) ON DELETE CASCADE,
  ext_variacao_id  text NOT NULL,
  sku              text NOT NULL DEFAULT '',
  item_id          uuid REFERENCES itens(id),
  qtd_canal        int,
  qtd_enviada      int,
  UNIQUE (anuncio_id, ext_variacao_id)
);
CREATE INDEX mkt_variacoes_item ON mkt_variacoes (tenant_id, item_id) WHERE item_id IS NOT NULL;
ALTER TABLE mkt_variacoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_variacoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_variacoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mkt_variacoes;
DROP TABLE mkt_anuncios;
