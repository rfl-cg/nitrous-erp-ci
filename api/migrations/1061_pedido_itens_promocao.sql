-- OE-22: desconto promocional e de cupom por linha, separados do desconto manual (subtotal = valor − manual − promoção − cupom).
-- promocao_id guarda só o número (e o texto vai junto): excluir a promoção não mexe em pedido gravado.
-- +goose Up
ALTER TABLE pedido_itens ADD COLUMN promocao_id uuid;
ALTER TABLE pedido_itens ADD COLUMN promocao_origem text;
ALTER TABLE pedido_itens ADD COLUMN desconto_promocao numeric(14,2) NOT NULL DEFAULT 0 CHECK (desconto_promocao >= 0);
ALTER TABLE pedido_itens ADD COLUMN desconto_cupom numeric(14,2) NOT NULL DEFAULT 0 CHECK (desconto_cupom >= 0);

-- +goose Down
ALTER TABLE pedido_itens DROP COLUMN desconto_cupom, DROP COLUMN desconto_promocao, DROP COLUMN promocao_origem, DROP COLUMN promocao_id;
