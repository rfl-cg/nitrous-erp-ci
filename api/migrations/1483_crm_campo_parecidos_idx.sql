-- +goose Up
-- «Clientes parecidos» da sugestão de pedido compara a cidade do endereço principal (lower(cidade)).
CREATE INDEX IF NOT EXISTS pessoa_enderecos_cidade_idx ON pessoa_enderecos (tenant_id, lower(cidade)) WHERE principal;

-- +goose Down
DROP INDEX IF EXISTS pessoa_enderecos_cidade_idx;
