-- CON-05b: nova pendência «total» nos pedidos dos canais: o canal (Amazon) informou desconto sem o valor líquido, e o Nitrous não cria a
-- venda nem emite nota com um total que não consegue confirmar.
-- +goose Up
ALTER TABLE mkt_pedidos DROP CONSTRAINT mkt_pedidos_pendencia_codigo_check;
ALTER TABLE mkt_pedidos ADD CONSTRAINT mkt_pedidos_pendencia_codigo_check
  CHECK (pendencia_codigo IN ('', 'sem_itens', 'item_sem_vinculo', 'cliente', 'situacao', 'estoque', 'financeiro', 'erro', 'total'));

-- +goose Down
UPDATE mkt_pedidos SET pendencia_codigo = 'erro' WHERE pendencia_codigo = 'total';
ALTER TABLE mkt_pedidos DROP CONSTRAINT mkt_pedidos_pendencia_codigo_check;
ALTER TABLE mkt_pedidos ADD CONSTRAINT mkt_pedidos_pendencia_codigo_check
  CHECK (pendencia_codigo IN ('', 'sem_itens', 'item_sem_vinculo', 'cliente', 'situacao', 'estoque', 'financeiro', 'erro'));
