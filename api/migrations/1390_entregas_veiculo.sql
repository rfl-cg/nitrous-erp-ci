-- +goose Up
-- ENT-02: a carga guarda o veículo em que sai (opcional: cargas montadas à mão continuam sem veículo).
ALTER TABLE entregas ADD COLUMN veiculo_id uuid REFERENCES entrega_veiculos(id);

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE entregas DROP COLUMN veiculo_id;
