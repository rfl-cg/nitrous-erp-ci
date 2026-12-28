-- +goose Up
-- O grupo Vendedor (criado no cadastro da empresa) passa a ver produtos e serviços.
UPDATE grupos_acesso
SET permissoes = permissoes || ARRAY['itens.produtos.ver','itens.servicos.ver']
WHERE nome = 'Vendedor' AND NOT sistema AND NOT ('itens.produtos.ver' = ANY(permissoes));

-- +goose Down
SELECT 1;
