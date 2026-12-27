-- +goose Up
-- ENT-02: os veículos das entregas (placa, descrição e o entregador que costuma dirigir). «Montar cargas do dia» sugere uma carga por
-- veículo ativo, já com o entregador padrão. O entregador é o mesmo funcionário das cargas (nada de cadastro novo de motorista).
CREATE TABLE entrega_veiculos (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  placa          text NOT NULL CHECK (placa <> ''),
  descricao      text NOT NULL DEFAULT '',
  entregador_id  uuid REFERENCES funcionarios(id),
  ativo          boolean NOT NULL DEFAULT true,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  deleted_at     timestamptz
);
CREATE UNIQUE INDEX entrega_veiculos_placa ON entrega_veiculos (tenant_id, placa) WHERE deleted_at IS NULL;
ALTER TABLE entrega_veiculos ENABLE ROW LEVEL SECURITY;
ALTER TABLE entrega_veiculos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON entrega_veiculos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE entrega_veiculos;
