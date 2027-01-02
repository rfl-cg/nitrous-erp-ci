-- +goose Up
-- Desfazer a importação do GestãoClick de um recurso numa loja (TROCA-78, lacuna L3): roda na mesma fila das execuções (uma por
-- vez na empresa) com o tipo «desfazer», e o estorno do saldo é um movimento com origem própria («estorno_migracao»). Nenhum
-- movimento é apagado.
ALTER TABLE migracao_gc_execucoes DROP CONSTRAINT migracao_gc_execucoes_tipo_check;
ALTER TABLE migracao_gc_execucoes ADD CONSTRAINT migracao_gc_execucoes_tipo_check CHECK (tipo IN ('migracao', 'previa', 'desfazer'));

ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','devolucao','migracao','perda','devolucao_compra','contagem','estorno_contagem','estorno_migracao'));

-- +goose Down
DELETE FROM estoque_movimentos WHERE origem = 'estorno_migracao';
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','devolucao','migracao','perda','devolucao_compra','contagem','estorno_contagem'));

DELETE FROM migracao_gc_execucoes WHERE tipo = 'desfazer';
ALTER TABLE migracao_gc_execucoes DROP CONSTRAINT migracao_gc_execucoes_tipo_check;
ALTER TABLE migracao_gc_execucoes ADD CONSTRAINT migracao_gc_execucoes_tipo_check CHECK (tipo IN ('migracao', 'previa'));
