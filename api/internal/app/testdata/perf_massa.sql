-- A carga em bloco pode superar os 90 s do pool. Somente nesta transação de preparo.
SET LOCAL statement_timeout = '10min';
-- PERF-01: massa de volume para medir listas e relatórios (executada como superusuário, sem RLS).
-- Tokens trocados pelo teste: @TENANT@ (uuid da empresa), @CLI@, @ITM@, @PED@, @LANC@. Tudo com dados fictícios @nitrous.test.
-- A carga roda numa transação só: sem ANALYZE entre os passos o planejador e os gatilhos (resumos, FKs) trabalham sem
-- estatística das tabelas que acabaram de encher e um plano ruim passa do statement_timeout (PERF-02).
-- Reaproveita o que a empresa nova já tem: loja, vendedor, situações, plano de contas, forma de pagamento e conta bancária.
CREATE TEMP TABLE _ref AS SELECT
  (SELECT id FROM lojas WHERE tenant_id = '@TENANT@' ORDER BY id LIMIT 1) loja,
  (SELECT id FROM funcionarios WHERE tenant_id = '@TENANT@' ORDER BY id LIMIT 1) vendedor,
  (SELECT id FROM contas_bancarias WHERE tenant_id = '@TENANT@' ORDER BY id LIMIT 1) conta,
  (SELECT id FROM formas_pagamento WHERE tenant_id = '@TENANT@' ORDER BY id LIMIT 1) forma,
  ARRAY(SELECT id FROM situacoes_pedido WHERE tenant_id = '@TENANT@' AND etapa = 'orcamento' ORDER BY ordem) sit_orc,
  ARRAY(SELECT id FROM situacoes_pedido WHERE tenant_id = '@TENANT@' AND etapa = 'venda' ORDER BY ordem) sit_venda,
  (SELECT id FROM situacoes_financeiro WHERE tenant_id = '@TENANT@' AND NOT quitado ORDER BY ordem LIMIT 1) fin_aberto,
  (SELECT id FROM situacoes_financeiro WHERE tenant_id = '@TENANT@' AND quitado ORDER BY ordem LIMIT 1) fin_quitado,
  ARRAY(SELECT id FROM plano_contas WHERE tenant_id = '@TENANT@' AND movimentacao = 'recebimento' ORDER BY codigo) pc_rec,
  ARRAY(SELECT id FROM plano_contas WHERE tenant_id = '@TENANT@' AND movimentacao = 'pagamento' ORDER BY codigo) pc_pag;

INSERT INTO pessoas (id, tenant_id, papel, codigo, tipo_pessoa, nome, email, busca, created_at, updated_at)
SELECT gen_random_uuid(), '@TENANT@', 'cliente', 100000 + g, 'PF', 'Cliente Perf ' || g, 'cliente' || g || '@nitrous.test',
       lower('cliente perf ' || g), now() - (g % 700) * interval '1 day', now()
FROM generate_series(1, @CLI@) g;
CREATE TEMP TABLE _cli AS SELECT row_number() OVER (ORDER BY codigo) rn, id FROM pessoas WHERE tenant_id = '@TENANT@' AND papel = 'cliente' AND nome LIKE 'Cliente Perf %';
ANALYZE pessoas;
ANALYZE _cli;

INSERT INTO itens (id, tenant_id, tipo, codigo, nome, custo, valor_venda, busca, created_at, updated_at)
SELECT gen_random_uuid(), '@TENANT@', 'produto', 'PERF' || g, 'Produto Perf ' || g, 5 + (g % 50), 10 + (g % 90),
       lower('produto perf ' || g), now() - (g % 700) * interval '1 day', now()
FROM generate_series(1, @ITM@) g;
CREATE TEMP TABLE _itm AS SELECT row_number() OVER (ORDER BY codigo) rn, id, custo, valor_venda FROM itens WHERE tenant_id = '@TENANT@' AND codigo LIKE 'PERF%';
ANALYZE itens;
ANALYZE _itm;

INSERT INTO item_lojas (tenant_id, item_id, loja_id, atual, minimo)
SELECT '@TENANT@', i.id, r.loja, (i.rn % 40), (i.rn % 10) FROM _itm i, _ref r;
INSERT INTO estoque_movimentos (id, tenant_id, loja_id, item_id, tipo, quantidade, saldo_apos, custo_unit, origem, descricao, created_at)
SELECT gen_random_uuid(), '@TENANT@', r.loja, i.id, 'entrada', 1 + (i.rn % 40), (i.rn % 40) + 1, i.custo, 'saldo_inicial', 'Saldo inicial (perf)',
       now() - ((i.rn + k) % 700) * interval '1 day'
FROM _itm i, _ref r, generate_series(1, 2) k;

CREATE TEMP TABLE _ped AS SELECT g, gen_random_uuid() id FROM generate_series(1, @PED@) g;
ANALYZE _ped;
INSERT INTO pedidos (id, tenant_id, loja_id, etapa, tipo, numero_orcamento, numero_venda, situacao_orcamento_id, situacao_venda_id, cliente_id, vendedor_id,
                     data_orcamento, data_venda, prazo_entrega, total_produtos, total, token, busca, created_at, updated_at)
SELECT p.id, '@TENANT@', r.loja, CASE WHEN p.g % 2 = 0 THEN 'venda' ELSE 'orcamento' END, 'produto',
       CASE WHEN p.g % 2 = 1 OR p.g % 6 = 0 THEN p.g END, CASE WHEN p.g % 2 = 0 THEN p.g END,
       CASE WHEN p.g % 2 = 1 OR p.g % 6 = 0 THEN r.sit_orc[1 + p.g % 3] END, CASE WHEN p.g % 2 = 0 THEN r.sit_venda[1 + p.g % 3] END,
       c.id, r.vendedor,
       CASE WHEN p.g % 2 = 1 OR p.g % 6 = 0 THEN current_date - (p.g * 13 % 730) END, CASE WHEN p.g % 2 = 0 THEN current_date - (p.g * 13 % 730) END,
       current_date - (p.g * 13 % 730) + 7, 10 + (p.g * 37 % 50000) / 100.0, 10 + (p.g * 37 % 50000) / 100.0,
       md5('perf' || p.g), lower('cliente perf ' || c.rn), now() - (p.g * 13 % 730) * interval '1 day', now() - (p.g * 13 % 730) * interval '1 day'
FROM _ped p CROSS JOIN _ref r JOIN _cli c ON c.rn = 1 + (p.g::bigint * 7919) % @CLI@;
ANALYZE pedidos;
ANALYZE resumo_vendas_pedido;

INSERT INTO pedido_itens (tenant_id, pedido_id, ordem, item_id, tipo, quantidade, unidade, valor_unit, subtotal, custo_unit)
SELECT '@TENANT@', p.id, k, i.id, 'produto', 1 + (p.g + k) % 5, 'UN', i.valor_venda, i.valor_venda * (1 + (p.g + k) % 5), i.custo
FROM _ped p CROSS JOIN generate_series(1, 4) k JOIN _itm i ON i.rn = 1 + (p.g * 31 + k * 977) % @ITM@;

CREATE TEMP TABLE _lan AS SELECT g, gen_random_uuid() id FROM generate_series(1, @LANC@) g;
ANALYZE _lan;
INSERT INTO lancamentos (id, tenant_id, loja_id, numero, tipo, descricao, competencia, vencimento, valor, valor_pago, data_baixa, pessoa_id,
                         plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id, origem, origem_id, created_at, updated_at)
SELECT l.id, '@TENANT@', r.loja, l.g, CASE WHEN l.g % 2 = 0 THEN 'receber' ELSE 'pagar' END, 'Lançamento perf ' || l.g,
       current_date - (l.g * 11 % 700), current_date - (l.g * 11 % 700) + 10, 20 + (l.g * 53 % 90000) / 100.0,
       CASE WHEN l.g % 3 = 0 THEN 20 + (l.g * 53 % 90000) / 100.0 ELSE 0 END, CASE WHEN l.g % 3 = 0 THEN current_date - (l.g * 11 % 700) + 10 END,
       CASE WHEN l.g % 2 = 0 THEN c.id END,
       CASE WHEN l.g % 2 = 0 THEN r.pc_rec[1 + l.g % cardinality(r.pc_rec)] ELSE r.pc_pag[1 + l.g % cardinality(r.pc_pag)] END,
       r.forma, r.conta, CASE WHEN l.g % 3 = 0 THEN r.fin_quitado ELSE r.fin_aberto END, 'manual', NULL,
       now() - (l.g * 11 % 700) * interval '1 day', now()
FROM _lan l CROSS JOIN _ref r JOIN _cli c ON c.rn = 1 + (l.g::bigint * 104729) % @CLI@;
ANALYZE lancamentos;
INSERT INTO lancamento_baixas (id, tenant_id, lancamento_id, data, valor, forma_id, conta_id, ator_nome)
SELECT gen_random_uuid(), '@TENANT@', l.id, l.data_baixa, l.valor_pago, l.forma_pagamento_id, l.conta_bancaria_id, 'Perf'
FROM lancamentos l WHERE l.tenant_id = '@TENANT@' AND l.valor_pago > 0 AND l.descricao LIKE 'Lançamento perf %';
-- Contadores de numeração: a API que criar pedido depois da massa (PERF-02) continua de onde a massa parou, sem número repetido.
-- Mesmo bloco de cmd/carga/semear.sql («contadores de numeração»).
INSERT INTO contadores (tenant_id, entidade, valor)
SELECT '@TENANT@', e, v FROM (
  SELECT 'orcamento:' || loja_id AS e, max(numero_orcamento) AS v FROM pedidos WHERE tenant_id = '@TENANT@' GROUP BY loja_id
  UNION ALL SELECT 'venda:' || loja_id, max(numero_venda) FROM pedidos WHERE tenant_id = '@TENANT@' GROUP BY loja_id
  UNION ALL SELECT 'lancamento:' || loja_id, max(numero) FROM lancamentos WHERE tenant_id = '@TENANT@' GROUP BY loja_id
  UNION ALL SELECT papel, max(codigo) FROM pessoas WHERE tenant_id = '@TENANT@' GROUP BY papel) c WHERE v IS NOT NULL
ON CONFLICT (tenant_id, entidade) DO UPDATE SET valor = GREATEST(contadores.valor, EXCLUDED.valor);
-- Inclua os cadastros de referência criados por h.empresa nas estatísticas dos joins.
ANALYZE;
