-- PERM-07: as consultas medidas por perm07-planos.sql (as mesmas telas que o D-09 mede, nas quatro tabelas da rede).
-- Cada bloco roda sob o papel e a variável que o script principal definiu; nada aqui altera dados.
\echo -- P1 pedidos: lista de vendas (as 50 mais recentes)
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) SELECT p.id, p.total FROM pedidos p WHERE p.deleted_at IS NULL AND p.etapa = 'venda' ORDER BY p.data_venda DESC, p.id LIMIT 50;
\echo -- P2 pedidos: soma por situação no período (agregado, lê tudo)
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) SELECT p.situacao_venda_id, count(*)::int, coalesce(sum(p.total), 0) FROM pedidos p WHERE p.deleted_at IS NULL AND p.etapa = 'venda' AND p.data_venda >= current_date - 730 GROUP BY 1;
\echo -- P3 pedidos: um vendedor (o índice por vendedor_id)
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) SELECT p.id FROM pedidos p WHERE p.deleted_at IS NULL AND p.vendedor_id = :'func' ORDER BY p.created_at DESC LIMIT 50;
\echo -- C1 pessoas: lista de clientes (os 50 primeiros por nome)
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) SELECT p.id, p.nome FROM pessoas p WHERE p.papel = 'cliente' AND p.deleted_at IS NULL ORDER BY p.nome LIMIT 50;
\echo -- C2 pessoas: contagem de clientes
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) SELECT count(*) FROM pessoas p WHERE p.papel = 'cliente' AND p.deleted_at IS NULL;
\echo -- L1 lancamentos: contas a receber atrasadas (resumo)
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) SELECT count(*)::int, coalesce(sum(greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0)), 0) FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id WHERE l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo = 'receber' AND NOT s.quitado AND l.vencimento < current_date;
\echo -- L2 lancamentos: lista de atrasadas (as 5 mais antigas)
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) SELECT l.id, l.descricao, l.vencimento FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id WHERE l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo = 'receber' AND NOT s.quitado AND l.vencimento < current_date ORDER BY l.vencimento, l.numero, l.parcela LIMIT 5;
\echo -- A1 agenda_itens: o mês em volta de hoje
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF) SELECT a.id FROM agenda_itens a WHERE a.deleted_at IS NULL AND a.inicio >= now() - interval '30 days' AND a.inicio < now() + interval '30 days' ORDER BY a.inicio LIMIT 100;
