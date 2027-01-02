-- CV-10: etiquetas de envio em lote e lista de separação. O arquivo gerado (PDF ou ZPL) fica em mkt_etiquetas_lotes por 7 dias
-- (o service apaga os vencidos a cada geração); mkt_pedidos guarda o que aconteceu com a etiqueta de cada pedido.
-- docs/modulos/canais-venda.md §3.9.
-- +goose Up
CREATE TABLE mkt_etiquetas_lotes (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id   uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  user_id    uuid,
  formato    text NOT NULL CHECK (formato IN ('pdf', 'zpl')),
  nome       text NOT NULL,
  tipo       text NOT NULL,
  dados      bytea NOT NULL,
  qtd        int NOT NULL DEFAULT 0,
  pedidos    jsonb NOT NULL DEFAULT '[]',
  falhas     jsonb NOT NULL DEFAULT '[]',
  chave      text NOT NULL DEFAULT '',
  criado_em  timestamptz NOT NULL DEFAULT now(),
  expira_em  timestamptz NOT NULL
);
CREATE INDEX mkt_etiquetas_lotes_chave ON mkt_etiquetas_lotes (tenant_id, chave, criado_em DESC);
CREATE INDEX mkt_etiquetas_lotes_expira ON mkt_etiquetas_lotes (tenant_id, expira_em);
ALTER TABLE mkt_etiquetas_lotes ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_etiquetas_lotes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_etiquetas_lotes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

ALTER TABLE mkt_pedidos
  ADD COLUMN etiqueta_gerada_em   timestamptz,
  ADD COLUMN etiqueta_impressa_em timestamptz,
  ADD COLUMN etiqueta_erro        text NOT NULL DEFAULT '',
  ADD COLUMN etiqueta_lote_id     uuid;
CREATE INDEX mkt_pedidos_etiqueta ON mkt_pedidos (tenant_id, conta_id, criado_canal_em DESC) WHERE ext_envio_id <> '' AND cancelado_em IS NULL;

SELECT app_fk_tenant();

-- +goose Down
DROP INDEX mkt_pedidos_etiqueta;
ALTER TABLE mkt_pedidos DROP COLUMN etiqueta_gerada_em, DROP COLUMN etiqueta_impressa_em, DROP COLUMN etiqueta_erro, DROP COLUMN etiqueta_lote_id;
DROP TABLE mkt_etiquetas_lotes;
