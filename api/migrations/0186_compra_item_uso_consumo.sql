-- +goose Up
-- YT-01: item da NF-e do fornecedor marcado como «Ignorar (uso e consumo)»: não entra no estoque, só no financeiro.
-- A linha da compra é um serviço genérico («Uso e consumo»); a marca guarda a escolha por item (e o nome original fica em `detalhes`).
ALTER TABLE compra_itens ADD COLUMN uso_consumo boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE compra_itens DROP COLUMN uso_consumo;
