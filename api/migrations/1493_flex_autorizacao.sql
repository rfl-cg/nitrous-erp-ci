-- CRM-G11, revisão: o livro do flex guarda a autorização do código de gerente (linha de valor zero com o excesso autorizado)
-- para um excesso autorizado não ser cobrado do dono numa edição posterior. A marca «cancela» da situação (que estorna verba e
-- crédito do flex ao cancelar a venda) é a da migration 1120, a mesma que devolve estoque e cupom.

-- +goose Up
ALTER TABLE flex_movimentos ADD COLUMN excesso_autorizado numeric(14,2);
ALTER TABLE flex_movimentos DROP CONSTRAINT flex_movimentos_tipo_check;
ALTER TABLE flex_movimentos ADD CONSTRAINT flex_movimentos_tipo_check
  CHECK (tipo IN ('verba_faturamento', 'credito_acima_tabela', 'consumo_desconto', 'ajuste_gestor', 'autorizacao_gerente'));
ALTER TABLE flex_movimentos DROP CONSTRAINT flex_movimentos_valor_check;
ALTER TABLE flex_movimentos ADD CONSTRAINT flex_movimentos_valor_check CHECK ((tipo = 'autorizacao_gerente') = (valor = 0));
ALTER TABLE flex_movimentos ADD CONSTRAINT flex_movimentos_autorizacao_check
  CHECK ((tipo = 'autorizacao_gerente') = (excesso_autorizado IS NOT NULL AND excesso_autorizado >= 0 AND pedido_id IS NOT NULL));

-- +goose Down
ALTER TABLE flex_movimentos DROP CONSTRAINT flex_movimentos_autorizacao_check;
DELETE FROM flex_movimentos WHERE tipo = 'autorizacao_gerente';
ALTER TABLE flex_movimentos DROP CONSTRAINT flex_movimentos_valor_check;
ALTER TABLE flex_movimentos ADD CONSTRAINT flex_movimentos_valor_check CHECK (valor <> 0);
ALTER TABLE flex_movimentos DROP CONSTRAINT flex_movimentos_tipo_check;
ALTER TABLE flex_movimentos ADD CONSTRAINT flex_movimentos_tipo_check CHECK (tipo IN ('verba_faturamento', 'credito_acima_tabela', 'consumo_desconto', 'ajuste_gestor'));
ALTER TABLE flex_movimentos DROP COLUMN excesso_autorizado;
