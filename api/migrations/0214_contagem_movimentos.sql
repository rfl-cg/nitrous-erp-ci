-- LX-08: o ajuste da contagem e o seu desfazer entram em estoque_movimentos com origem própria (aparecem em Movimentações).
-- +goose Up
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','devolucao','migracao','perda','devolucao_compra','contagem','estorno_contagem'));

-- +goose Down
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','devolucao','migracao','perda','devolucao_compra'));
