-- +goose Up
-- V-06: relatório de comissões. Sem tabela nova: o relatório lê pedidos, funcionários e as baixas do Financeiro.
-- O grupo Vendedor passa a ver a própria comissão; quem tem "vendas.comissoes.todos" (ou "*") vê a de todos.
UPDATE grupos_acesso
SET permissoes = permissoes || ARRAY['vendas.comissoes.ver']
WHERE nome = 'Vendedor' AND NOT sistema AND NOT ('vendas.comissoes.ver' = ANY(permissoes));

-- +goose Down
UPDATE grupos_acesso SET permissoes = array_remove(array_remove(permissoes, 'vendas.comissoes.ver'), 'vendas.comissoes.todos');
