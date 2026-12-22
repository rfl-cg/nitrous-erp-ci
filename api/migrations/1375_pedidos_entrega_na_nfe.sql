-- X-39b: opção por pedido «Informar o local de entrega na NF-e». Desligada por padrão: a NF-e gerada da venda sai como sempre saiu.
-- Ligada, a nota leva o endereço de entrega do pedido como grupo entrega (documento e IE do cliente). Sem tabela nova: `pedidos` já tem RLS.

-- +goose Up
ALTER TABLE pedidos ADD COLUMN entrega_na_nfe boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE pedidos DROP COLUMN entrega_na_nfe;
