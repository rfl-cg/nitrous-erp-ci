-- OE-11: o desconto por antecipação nasce na parcela da venda ou da compra (percentual e último dia para pagar com desconto,
-- copiados da condição na hora de gerar) e segue para o lançamento do Financeiro. Na baixa, o sistema sugere o desconto
-- (a conta é feita na hora, como a multa e os juros da OE-17); o que o usuário confirmar vira o desconto concedido da baixa.

-- +goose Up
ALTER TABLE pedido_parcelas ADD COLUMN desconto_pct numeric(5,2) CHECK (desconto_pct IS NULL OR (desconto_pct > 0 AND desconto_pct < 100)),
  ADD COLUMN desconto_ate date,
  ADD CONSTRAINT pedido_parcelas_desc_ck CHECK ((desconto_pct IS NULL) = (desconto_ate IS NULL));
ALTER TABLE compra_parcelas ADD COLUMN desconto_pct numeric(5,2) CHECK (desconto_pct IS NULL OR (desconto_pct > 0 AND desconto_pct < 100)),
  ADD COLUMN desconto_ate date,
  ADD CONSTRAINT compra_parcelas_desc_ck CHECK ((desconto_pct IS NULL) = (desconto_ate IS NULL));
ALTER TABLE lancamentos ADD COLUMN desconto_antecip_pct numeric(5,2) CHECK (desconto_antecip_pct IS NULL OR (desconto_antecip_pct > 0 AND desconto_antecip_pct < 100)),
  ADD COLUMN desconto_antecip_ate date,
  ADD CONSTRAINT lancamentos_desc_antecip_ck CHECK ((desconto_antecip_pct IS NULL) = (desconto_antecip_ate IS NULL));

-- +goose Down
ALTER TABLE lancamentos DROP COLUMN desconto_antecip_ate, DROP COLUMN desconto_antecip_pct;
ALTER TABLE compra_parcelas DROP COLUMN desconto_ate, DROP COLUMN desconto_pct;
ALTER TABLE pedido_parcelas DROP COLUMN desconto_ate, DROP COLUMN desconto_pct;
