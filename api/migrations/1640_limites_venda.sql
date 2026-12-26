-- +goose Up
-- PERM-09 (docs/modulos/permissoes-v2.md §10): a trilha «quem liberou» também guarda a liberação de um limite de valor da pessoa («limite»,
-- com as chaves liberadas na referência). Os limites novos usam a tabela `limites` da 1616: as listas de tabelas e formas já têm coluna.
ALTER TABLE pedido_liberacoes DROP CONSTRAINT pedido_liberacoes_regra_check;
ALTER TABLE pedido_liberacoes ADD CONSTRAINT pedido_liberacoes_regra_check
  CHECK (regra IN ('desconto', 'preco_travado', 'parcelas', 'pedido_minimo', 'forma', 'tabela', 'abaixo_custo', 'alcada', 'limite_credito', 'limite'));

-- +goose Down
DELETE FROM pedido_liberacoes WHERE regra = 'limite';
ALTER TABLE pedido_liberacoes DROP CONSTRAINT pedido_liberacoes_regra_check;
ALTER TABLE pedido_liberacoes ADD CONSTRAINT pedido_liberacoes_regra_check
  CHECK (regra IN ('desconto', 'preco_travado', 'parcelas', 'pedido_minimo', 'forma', 'tabela', 'abaixo_custo', 'alcada', 'limite_credito'));
