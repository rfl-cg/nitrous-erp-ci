-- R-14: quem já via relatórios passa a poder salvar relatórios personalizados (o grupo pode tirar depois em Grupos de permissão).
-- Salvar não dá acesso a dado novo: a fonte continua exigindo a permissão do relatório de origem.
-- +goose Up
UPDATE grupos_acesso
SET permissoes = permissoes || ARRAY['relatorios.personalizados.editar']
WHERE NOT sistema
  AND NOT ('relatorios.personalizados.editar' = ANY(permissoes))
  AND EXISTS (SELECT 1 FROM unnest(permissoes) p WHERE p IN ('relatorios.cadastros.ver', 'relatorios.vendas.ver', 'relatorios.estoque.ver', 'relatorios.financeiro.ver', 'relatorios.fiscal.ver'));

-- +goose Down
UPDATE grupos_acesso SET permissoes = array_remove(permissoes, 'relatorios.personalizados.editar');
