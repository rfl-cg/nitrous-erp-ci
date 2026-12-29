-- D-09: as consultas mais pesadas do teste de carga, com plano real (rodar com o script carga-d09.sh ciclo).
SET app.tenant_id = '__TENANT__';
SET ROLE nitrous_app;
\echo ==== A clientes atrasados
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF) SELECT count(*) FROM pessoas p WHERE p.papel='cliente' AND p.deleted_at IS NULL AND EXISTS (SELECT 1 FROM lancamentos l JOIN situacoes_financeiro sf ON sf.id=l.situacao_id WHERE l.pessoa_id=p.id AND l.tipo='receber' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND NOT sf.quitado AND l.vencimento < current_date);
\echo ==== B receber vencido (resumo)
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF) SELECT count(*)::int, coalesce(sum(greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0)),0) FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id WHERE l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo = 'receber' AND NOT s.quitado AND l.vencimento < current_date;
\echo ==== C saldo da conta
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF) SELECT c.id, c.saldo_inicial + coalesce((SELECT sum(CASE l.tipo WHEN 'receber' THEN b.valor + b.juros + b.multa - b.desconto - b.tarifa ELSE -(b.valor + b.juros + b.multa - b.desconto + b.tarifa) END) FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id WHERE b.conta_id = c.id AND b.estornada_em IS NULL AND l.deleted_at IS NULL AND l.cancelado_em IS NULL), 0), (SELECT max(b.created_at) FROM lancamento_baixas b WHERE b.conta_id = c.id AND b.estornada_em IS NULL) FROM contas_bancarias c WHERE c.ativo;
\echo ==== D vendas por item (contagem)
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF) SELECT count(*)::int, coalesce(sum(p.total),0) FROM pedidos p JOIN lojas l ON l.id = p.loja_id JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.deleted_at IS NULL AND p.loja_id = (SELECT id FROM lojas ORDER BY nome LIMIT 1) AND p.etapa = 'venda' AND EXISTS (SELECT 1 FROM pedido_itens x WHERE x.pedido_id = p.id AND x.item_id = ANY(ARRAY(SELECT i.id FROM itens i WHERE i.id = (SELECT id FROM itens WHERE codigo='P000123') OR i.pai_id = (SELECT id FROM itens WHERE codigo='P000123')))) AND s.exibir_listagem;
\echo ==== D0 vendas por item (forma antiga)
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF) SELECT count(*)::int, coalesce(sum(p.total),0) FROM pedidos p JOIN lojas l ON l.id = p.loja_id JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.deleted_at IS NULL AND p.loja_id = (SELECT id FROM lojas ORDER BY nome LIMIT 1) AND p.etapa = 'venda' AND EXISTS (SELECT 1 FROM pedido_itens x JOIN itens i ON i.id = x.item_id WHERE x.pedido_id = p.id AND (x.item_id = (SELECT id FROM itens WHERE codigo='P000123') OR i.pai_id = (SELECT id FROM itens WHERE codigo='P000123'))) AND s.exibir_listagem;
\echo ==== E vendas: soma por situacao no periodo
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF) SELECT s.id, s.nome, count(*)::int, coalesce(sum(p.total),0) FROM pedidos p JOIN lojas l ON l.id = p.loja_id JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.deleted_at IS NULL AND p.etapa = 'venda' AND p.data_venda >= current_date - 730 GROUP BY 1,2;
\echo ==== F notas (contagem e soma)
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF) SELECT count(*), coalesce(sum(n.total),0) FROM notas_fiscais n WHERE n.deleted_at IS NULL AND n.modelo = 55 AND n.loja_id = (SELECT id FROM lojas ORDER BY nome LIMIT 1);
\echo ==== G receber lista (atrasadas, 5 mais antigas)
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF) SELECT l.id, l.descricao, l.vencimento FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id WHERE l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo = 'receber' AND NOT s.quitado AND l.vencimento < current_date ORDER BY l.vencimento, l.numero, l.parcela LIMIT 5;
