-- +goose Up
-- GAR-01: garantia do produto. O prazo fica na ficha do item (meses; nulo = sem garantia) e o fim da garantia é gravado na linha da venda,
-- com o prazo do dia da compra (mudar o item depois não muda a venda antiga). Só colunas: sem tabela nova, sem FK nova.
ALTER TABLE itens
  ADD COLUMN garantia_meses smallint CHECK (garantia_meses BETWEEN 0 AND 120),
  ADD COLUMN garantia_fornecedor_meses smallint CHECK (garantia_fornecedor_meses BETWEEN 0 AND 120);
ALTER TABLE pedido_itens ADD COLUMN garantia_ate date;

-- +goose Down
ALTER TABLE pedido_itens DROP COLUMN garantia_ate;
ALTER TABLE itens DROP COLUMN garantia_fornecedor_meses, DROP COLUMN garantia_meses;
