-- OE-05: aviso de venda no cadastro do cliente e do produto ("cliente com pendência", "produto descontinuado").
-- Só informa ao adicionar ao pedido; nunca bloqueia. Vazio = sem aviso.

-- +goose Up
ALTER TABLE pessoas ADD COLUMN aviso_venda text CHECK (aviso_venda IS NULL OR length(aviso_venda) <= 300);
ALTER TABLE itens ADD COLUMN aviso_venda text CHECK (aviso_venda IS NULL OR length(aviso_venda) <= 300);

-- +goose Down
ALTER TABLE itens DROP COLUMN aviso_venda;
ALTER TABLE pessoas DROP COLUMN aviso_venda;
