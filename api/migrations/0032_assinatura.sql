-- +goose Up
-- Aceite do cliente: uma assinatura por pedido ou OS, preservada após editar.

CREATE TABLE assinaturas (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  pedido_id   uuid REFERENCES pedidos(id) ON DELETE CASCADE,
  os_id       uuid REFERENCES ordens_servico(id) ON DELETE CASCADE,
  etapa       text NOT NULL CHECK (etapa IN ('orcamento','venda','os')),
  nome        text NOT NULL,
  cpf         text,
  hash        text NOT NULL,
  ip          text,
  user_agent  text,
  created_at  timestamptz NOT NULL DEFAULT now(),
  CHECK ((pedido_id IS NOT NULL) <> (os_id IS NOT NULL)),
  CHECK ((etapa = 'os') = (os_id IS NOT NULL))
);
CREATE UNIQUE INDEX assinaturas_pedido_uq ON assinaturas (tenant_id, pedido_id) WHERE pedido_id IS NOT NULL;
CREATE UNIQUE INDEX assinaturas_os_uq ON assinaturas (tenant_id, os_id) WHERE os_id IS NOT NULL;
CREATE INDEX ON assinaturas (tenant_id, pedido_id, created_at DESC) WHERE pedido_id IS NOT NULL;
CREATE INDEX ON assinaturas (tenant_id, os_id, created_at DESC) WHERE os_id IS NOT NULL;

ALTER TABLE assinaturas ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON assinaturas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE assinaturas;
