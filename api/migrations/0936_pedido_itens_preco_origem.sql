-- OE-24: de onde veio o preço da linha («Tabela Atacado · a partir de 12 un»). Vazio = preço digitado ou da tabela, como sempre.
-- +goose Up
ALTER TABLE pedido_itens ADD COLUMN preco_origem text;

-- +goose Down
ALTER TABLE pedido_itens DROP COLUMN preco_origem;
