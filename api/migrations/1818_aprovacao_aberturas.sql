-- +goose Up
-- PERM-28b: quando cada pessoa abriu um pedido para decidir, para medir o tempo entre abrir e decidir. Só a primeira abertura vale.
CREATE TABLE aprovacao_aberturas (
 tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
 aprovacao_id uuid NOT NULL REFERENCES aprovacoes(id) ON DELETE CASCADE,
 usuario_id uuid NOT NULL REFERENCES users(id),
 aberta_em timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (aprovacao_id, usuario_id)
);
CREATE INDEX aprovacao_aberturas_usuario ON aprovacao_aberturas(tenant_id, usuario_id);
ALTER TABLE aprovacao_aberturas ENABLE ROW LEVEL SECURITY;
ALTER TABLE aprovacao_aberturas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON aprovacao_aberturas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT ON aprovacao_aberturas TO nitrous_app;
SELECT app_fk_tenant();

-- +goose Down
DROP TABLE aprovacao_aberturas;
