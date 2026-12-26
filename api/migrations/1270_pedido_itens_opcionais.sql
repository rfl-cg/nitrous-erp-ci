-- ORC-03: linha opcional do orçamento. A linha aparece para o cliente, mas só entra no total quando ele a aceita no link público
-- (`opcional_aceito` = true). Sem tabela nova: nenhuma FK nova, o RLS de `pedido_itens` continua valendo. Padrão: linha fechada.

-- +goose Up
ALTER TABLE pedido_itens
  ADD COLUMN opcional boolean NOT NULL DEFAULT false,
  ADD COLUMN opcional_aceito boolean,
  ADD CONSTRAINT pedido_itens_opcional_aceito_chk CHECK (opcional OR opcional_aceito IS NULL);

-- +goose Down
ALTER TABLE pedido_itens DROP CONSTRAINT pedido_itens_opcional_aceito_chk, DROP COLUMN opcional_aceito, DROP COLUMN opcional;
