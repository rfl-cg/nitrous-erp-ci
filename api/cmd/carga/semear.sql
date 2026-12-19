-- D-09: volume realista para UMA empresa de teste com 2 lojas. Cada bloco marcado com três sustenidos roda como uma instrução.
-- Marcadores: {{T}} = tenant, {{NCLI}} clientes, {{NFOR}} fornecedores, {{NITEM}} produtos, {{NSERV}} serviços,
-- {{NPED}} pedidos, {{NLANC}} lançamentos, {{NNOTA}} notas. Dados fictícios (@nitrous.test); só roda em banco de teste (ver main.go).

-- ### referências
CREATE TEMP TABLE ref AS SELECT
  (SELECT array_agg(id ORDER BY nome) FROM lojas WHERE tenant_id = '{{T}}') AS lojas,
  (SELECT array_agg(id ORDER BY ordem) FROM situacoes_pedido WHERE tenant_id = '{{T}}' AND etapa = 'venda') AS sit_venda,
  (SELECT array_agg(id ORDER BY ordem) FROM situacoes_pedido WHERE tenant_id = '{{T}}' AND etapa = 'orcamento') AS sit_orc,
  (SELECT array_agg(id) FROM plano_contas WHERE tenant_id = '{{T}}' AND movimentacao = 'recebimento' AND nivel = 3) AS plano_rec,
  (SELECT array_agg(id) FROM plano_contas WHERE tenant_id = '{{T}}' AND movimentacao = 'pagamento' AND nivel = 3) AS plano_pag,
  (SELECT array_agg(id ORDER BY nome) FROM formas_pagamento WHERE tenant_id = '{{T}}') AS formas,
  (SELECT id FROM contas_bancarias WHERE tenant_id = '{{T}}' ORDER BY created_at LIMIT 1) AS conta,
  (SELECT id FROM situacoes_financeiro WHERE tenant_id = '{{T}}' AND NOT quitado LIMIT 1) AS fin_aberto,
  (SELECT id FROM situacoes_financeiro WHERE tenant_id = '{{T}}' AND quitado LIMIT 1) AS fin_conf,
  (SELECT id FROM unidades WHERE tenant_id = '{{T}}' ORDER BY sigla DESC LIMIT 1) AS unidade,
  (SELECT grupo_id FROM users WHERE tenant_id = '{{T}}' ORDER BY created_at LIMIT 1) AS grupo_user;

-- ### vendedores (funcionários)
INSERT INTO funcionarios (id, tenant_id, codigo, nome, ativo, email, comissao_pct)
SELECT gen_random_uuid(), '{{T}}', 900 + g, 'Vendedor Carga ' || g, true, 'vendedor' || g || '.carga@nitrous.test', 3
FROM generate_series(1, 6) g;
CREATE TEMP TABLE vend AS SELECT row_number() OVER (ORDER BY codigo) AS rn, id FROM funcionarios WHERE tenant_id = '{{T}}' AND codigo > 900;

-- ### clientes
INSERT INTO pessoas (id, tenant_id, papel, codigo, tipo_pessoa, ativo, nome, razao_social, documento, email, telefone, celular, vendedor_id, limite_credito, busca, created_at, updated_at)
SELECT gen_random_uuid(), '{{T}}', 'cliente', i, tp, i % 25 <> 0, nome, CASE WHEN tp = 'PJ' THEN nome || ' Ltda' END, doc,
  'cliente' || i || '@nitrous.test', '1133' || lpad((i % 100000)::text, 6, '0'), '119' || lpad(((i * 7) % 100000000)::text, 8, '0'),
  (SELECT id FROM vend WHERE rn = 1 + (i % 6)), 5000, lower(nome || ' ' || doc || ' cliente' || i || '@nitrous.test ' || i),
  now() - ((i % 1095) || ' days')::interval, now() - ((i % 400) || ' days')::interval
FROM (SELECT i, CASE WHEN i % 5 = 0 THEN 'PJ' ELSE 'PF' END AS tp,
        lpad(i::text, CASE WHEN i % 5 = 0 THEN 14 ELSE 11 END, '0') AS doc,
        (ARRAY['Ana','Bruno','Carlos','Daniela','Eduardo','Fernanda','Gustavo','Helena','Igor','Julia','Kleber','Larissa','Marcos','Natalia','Otavio','Paula','Rafael','Sandra','Tiago','Vitoria'])[1 + i % 20]
        || ' ' || (ARRAY['Silva','Souza','Oliveira','Santos','Lima','Pereira','Costa','Ferreira','Rodrigues','Almeida','Nascimento','Araujo','Ribeiro','Carvalho','Gomes','Martins','Barbosa','Rocha','Dias','Moreira','Cardoso','Teixeira','Mendes','Freitas','Nunes','Pinto','Campos','Melo','Reis','Lopes'])[1 + (i / 20) % 30]
        || ' ' || i AS nome
      FROM generate_series(1, {{NCLI}}) i) c;
INSERT INTO pessoa_enderecos (id, tenant_id, pessoa_id, principal, cep, logradouro, numero, bairro, cidade, uf, ordem)
SELECT gen_random_uuid(), '{{T}}', p.id, true, '01001000', 'Rua Carga ' || p.codigo, (p.codigo % 900 + 1)::text,
  (ARRAY['Centro','Jardins','Vila Nova','Boa Vista','Industrial','Bela Vista'])[1 + p.codigo % 6],
  (ARRAY['São Paulo','Campinas','Santos','Curitiba','Belo Horizonte','Rio de Janeiro','Porto Alegre','Recife','Salvador','Goiânia','Londrina','Joinville'])[1 + p.codigo % 12],
  (ARRAY['SP','SP','SP','PR','MG','RJ','RS','PE','BA','GO','PR','SC'])[1 + p.codigo % 12], 0
FROM pessoas p WHERE p.tenant_id = '{{T}}' AND p.papel = 'cliente';
CREATE TEMP TABLE cli AS SELECT codigo::int AS rn, id, nome FROM pessoas WHERE tenant_id = '{{T}}' AND papel = 'cliente';

-- ### fornecedores
INSERT INTO pessoas (id, tenant_id, papel, codigo, tipo_pessoa, ativo, nome, documento, email, busca)
SELECT gen_random_uuid(), '{{T}}', 'fornecedor', i, 'PJ', true, 'Fornecedor Carga ' || i, lpad((900000 + i)::text, 14, '0'),
  'fornecedor' || i || '@nitrous.test', lower('fornecedor carga ' || i)
FROM generate_series(1, {{NFOR}}) i;
CREATE TEMP TABLE forn AS SELECT row_number() OVER (ORDER BY codigo)::int AS rn, id FROM pessoas WHERE tenant_id = '{{T}}' AND papel = 'fornecedor';

-- ### itens
INSERT INTO itens (id, tenant_id, tipo, codigo, codigo_barras, nome, unidade_id, ativo, movimenta_estoque, emite_nota, custo, custo_medio, valor_venda, ncm, busca, created_at, updated_at, catalogo_atualizado_em)
SELECT gen_random_uuid(), '{{T}}', CASE WHEN i <= {{NITEM}} THEN 'produto' ELSE 'servico' END,
  CASE WHEN i <= {{NITEM}} THEN 'P' ELSE 'S' END || lpad(i::text, 6, '0'),
  CASE WHEN i <= {{NITEM}} THEN '789' || lpad(i::text, 10, '0') END,
  (ARRAY['Parafuso','Porca','Arruela','Cabo','Tomada','Lâmpada','Registro','Torneira','Tinta','Rolo','Pincel','Broca','Disco','Luva','Fita'])[1 + i % 15]
  || ' ' || (ARRAY['Aço','Inox','Zincado','Branco','Preto','Premium','Reforçado','Médio','Grande','Pequeno'])[1 + (i / 15) % 10] || ' ' || i,
  (SELECT unidade FROM ref), true, i <= {{NITEM}}, i <= {{NITEM}}, round((5 + (i % 200))::numeric, 2), round((5 + (i % 200))::numeric, 2),
  round((9 + (i % 200) * 1.6)::numeric, 2), '73181500',
  lower((ARRAY['Parafuso','Porca','Arruela','Cabo','Tomada','Lampada','Registro','Torneira','Tinta','Rolo','Pincel','Broca','Disco','Luva','Fita'])[1 + i % 15]
   || ' ' || (ARRAY['Aco','Inox','Zincado','Branco','Preto','Premium','Reforcado','Medio','Grande','Pequeno'])[1 + (i / 15) % 10] || ' ' || i
   || ' ' || CASE WHEN i <= {{NITEM}} THEN 'P' ELSE 'S' END || lpad(i::text, 6, '0')),
  now() - ((i % 900) || ' days')::interval, now() - ((i % 300) || ' days')::interval, now() - ((i % 300) || ' days')::interval
FROM generate_series(1, {{NITEM}} + {{NSERV}}) i;
INSERT INTO item_lojas (tenant_id, item_id, loja_id, minimo, maximo, atual, custo_medio)
SELECT '{{T}}', i.id, l, 10, 500, ((hashtext(i.id::text || l::text) & 1023) % 300) - 20, i.custo_medio
FROM itens i, unnest((SELECT lojas FROM ref)) l WHERE i.tenant_id = '{{T}}' AND i.tipo = 'produto';
CREATE TEMP TABLE it AS SELECT row_number() OVER (ORDER BY codigo)::int AS rn, id, codigo, nome, valor_venda, custo FROM itens WHERE tenant_id = '{{T}}' AND tipo = 'produto';

-- ### pedidos (esqueleto)
CREATE TEMP TABLE tp AS
SELECT x.*, row_number() OVER (PARTITION BY lojaidx, etapa ORDER BY dt, i)::bigint AS num
FROM (SELECT gen_random_uuid() AS id, g AS i, g % 2 AS lojaidx, CASE WHEN g % 5 < 3 THEN 'venda' ELSE 'orcamento' END AS etapa,
        current_date - (random() * 1095)::int AS dt, 1 + (random() * 4)::int AS nit,
        1 + floor(power(random(), 2) * {{NCLI}})::int AS cli, 1 + (random() * 5)::int AS vend,
        random() AS rs
      FROM generate_series(1, {{NPED}}) g) x;
CREATE TEMP TABLE tpi AS
SELECT tp.id AS pedido_id, n AS ordem, it.id AS item_id, it.nome, it.codigo, q, it.valor_venda AS vu, it.custo, round(q * it.valor_venda, 2) AS sub
FROM tp CROSS JOIN LATERAL (SELECT n, 1 + (random() * 4)::int AS q, 1 + floor(random() * {{NITEM}})::int AS rn FROM generate_series(1, tp.nit) n) k
JOIN it ON it.rn = k.rn;
CREATE INDEX ON tpi (pedido_id);
CREATE TEMP TABLE tot AS SELECT pedido_id, sum(sub) AS t FROM tpi GROUP BY 1;
CREATE INDEX ON tot (pedido_id);

-- ### pedidos
INSERT INTO pedidos (id, tenant_id, loja_id, etapa, tipo, numero_orcamento, numero_venda, situacao_orcamento_id, situacao_venda_id, cliente_id, vendedor_id,
  data_orcamento, data_venda, validade_ate, total_produtos, total, condicao, token, busca, created_at, updated_at)
SELECT tp.id, '{{T}}', (SELECT lojas[1 + tp.lojaidx] FROM ref), tp.etapa, 'produto',
  CASE WHEN tp.etapa = 'orcamento' THEN tp.num END, CASE WHEN tp.etapa = 'venda' THEN tp.num END,
  CASE WHEN tp.etapa = 'orcamento' THEN (SELECT sit_orc[CASE WHEN tp.rs < .55 THEN 3 WHEN tp.rs < .75 THEN 1 WHEN tp.rs < .90 THEN 2 ELSE 4 END] FROM ref) END,
  CASE WHEN tp.etapa = 'venda' THEN (SELECT sit_venda[CASE WHEN tp.rs < .70 THEN 3 WHEN tp.rs < .85 THEN 1 WHEN tp.rs < .95 THEN 2 ELSE 4 END] FROM ref) END,
  c.id, v.id, CASE WHEN tp.etapa = 'orcamento' THEN tp.dt END, CASE WHEN tp.etapa = 'venda' THEN tp.dt END,
  CASE WHEN tp.etapa = 'orcamento' THEN tp.dt + 30 END, tot.t, tot.t, 'avista', md5(tp.id::text || 'tok'),
  lower(tp.num::text || ' ' || c.nome), tp.dt + time '10:00', tp.dt + time '10:00'
FROM tp JOIN tot ON tot.pedido_id = tp.id JOIN cli c ON c.rn = tp.cli JOIN vend v ON v.rn = tp.vend;

-- ### itens dos pedidos
INSERT INTO pedido_itens (tenant_id, pedido_id, ordem, item_id, tipo, quantidade, unidade, valor_unit, desconto, subtotal, custo_unit)
SELECT '{{T}}', pedido_id, ordem, item_id, 'produto', q, 'UN', vu, 0, sub, custo FROM tpi;

-- ### parcelas das vendas
INSERT INTO pedido_parcelas (tenant_id, pedido_id, numero, vencimento, valor, forma_id)
SELECT '{{T}}', tp.id, n, tp.dt + 30 * n, round(tot.t / np, 2), (SELECT formas[1 + (tp.i % 8)] FROM ref)
FROM tp JOIN tot ON tot.pedido_id = tp.id CROSS JOIN LATERAL (SELECT 1 + tp.i % 3 AS np) a CROSS JOIN LATERAL generate_series(1, a.np) n
WHERE tp.etapa = 'venda';

-- ### lançamentos a receber (das parcelas das vendas concretizadas)
CREATE TEMP TABLE lr AS
SELECT gen_random_uuid() AS id, pp.pedido_id, pp.numero AS parcela, pp.valor, pp.vencimento, pp.forma_id, tp.lojaidx, tp.cli, tp.dt, tp.i,
  pp.vencimento < current_date - 10 AND random() < .85 AS pago, row_number() OVER (ORDER BY pp.vencimento, pp.pedido_id)::bigint AS rn
FROM pedido_parcelas pp JOIN tp ON tp.id = pp.pedido_id
JOIN pedidos pd ON pd.id = tp.id AND pd.situacao_venda_id = (SELECT sit_venda[3] FROM ref)
WHERE pp.tenant_id = '{{T}}';
INSERT INTO lancamentos (id, tenant_id, loja_id, numero, tipo, descricao, competencia, vencimento, valor, valor_pago, data_baixa, pessoa_id, plano_conta_id,
  forma_pagamento_id, conta_bancaria_id, situacao_id, parcela, parcelas, origem, origem_id, created_at, updated_at)
SELECT lr.id, '{{T}}', (SELECT lojas[1 + lr.lojaidx] FROM ref), lr.rn, 'receber', 'Venda ' || lr.i || ' parcela ' || lr.parcela, lr.dt, lr.vencimento, lr.valor,
  CASE WHEN lr.pago THEN lr.valor ELSE 0 END, CASE WHEN lr.pago THEN lr.vencimento + (lr.i % 5) END, c.id,
  (SELECT plano_rec[1 + (lr.i % array_length(plano_rec, 1))] FROM ref), lr.forma_id, (SELECT conta FROM ref),
  (SELECT CASE WHEN lr.pago THEN fin_conf ELSE fin_aberto END FROM ref), lr.parcela, 1, 'venda', lr.pedido_id, lr.dt + time '10:00', lr.dt + time '10:00'
FROM lr JOIN cli c ON c.rn = lr.cli;

-- ### lançamentos a pagar e avulsos
CREATE TEMP TABLE base AS SELECT idx, coalesce((SELECT max(numero) FROM lancamentos WHERE tenant_id = '{{T}}' AND loja_id = (SELECT lojas[1 + idx] FROM ref)), 0) AS mx FROM generate_series(0, 1) idx;
INSERT INTO lancamentos (id, tenant_id, loja_id, numero, tipo, descricao, competencia, vencimento, valor, valor_pago, data_baixa, pessoa_id, plano_conta_id,
  forma_pagamento_id, conta_bancaria_id, situacao_id, parcela, parcelas, origem, created_at, updated_at)
SELECT gen_random_uuid(), '{{T}}', (SELECT lojas[1 + g % 2] FROM ref),
  (SELECT mx FROM base WHERE idx = g % 2) + (g / 2) + 1,
  'pagar', 'Despesa carga ' || g, d - 5, d, v, CASE WHEN pago THEN v ELSE 0 END, CASE WHEN pago THEN d + (g % 4) END,
  (SELECT id FROM forn WHERE rn = 1 + g % {{NFOR}}), (SELECT plano_pag[1 + g % array_length(plano_pag, 1)] FROM ref), (SELECT formas[1 + g % 8] FROM ref),
  (SELECT conta FROM ref), (SELECT CASE WHEN pago THEN fin_conf ELSE fin_aberto END FROM ref), 1, 1, 'manual', d + time '09:00', d + time '09:00'
FROM (SELECT g, current_date - 1095 + (random() * 1185)::int AS d, round((20 + random() * 2000)::numeric, 2) AS v FROM generate_series(1, GREATEST({{NLANC}} - (SELECT count(*) FROM lr), 0)::int) g) x
CROSS JOIN LATERAL (SELECT x.d < current_date - 10 AND random() < .9 AS pago) p;

-- ### baixas
INSERT INTO lancamento_baixas (id, tenant_id, lancamento_id, data, valor, forma_id, conta_id, automatica)
SELECT gen_random_uuid(), '{{T}}', id, data_baixa, valor_pago, forma_pagamento_id, conta_bancaria_id, false
FROM lancamentos WHERE tenant_id = '{{T}}' AND valor_pago > 0 AND data_baixa IS NOT NULL;

-- ### notas fiscais
CREATE TEMP TABLE tn AS
SELECT gen_random_uuid() AS id, row_number() OVER (ORDER BY tp.dt, tp.i)::int AS i, tp.id AS pedido_id, tp.lojaidx, tp.dt, tp.cli, tot.t, tp.rs
FROM tp JOIN tot ON tot.pedido_id = tp.id JOIN pedidos pd ON pd.id = tp.id AND pd.situacao_venda_id = (SELECT sit_venda[3] FROM ref)
WHERE tp.etapa = 'venda' ORDER BY random() LIMIT {{NNOTA}};
CREATE TEMP TABLE tn2 AS SELECT tn.*, CASE WHEN i % 5 < 3 THEN 55 ELSE 65 END::smallint AS modelo,
  row_number() OVER (PARTITION BY lojaidx, CASE WHEN i % 5 < 3 THEN 55 ELSE 65 END ORDER BY dt, i)::bigint AS num FROM tn;
INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, serie, numero, origem, status, ambiente, tipo_operacao, finalidade, emissao, pedido_id, destinatario_id,
  total_produtos, total, chave, protocolo, autorizada_em, token, busca, created_at, updated_at, simulado)
SELECT n.id, '{{T}}', (SELECT lojas[1 + n.lojaidx] FROM ref), n.modelo, 1, n.num, 'venda',
  CASE WHEN n.rs < .90 THEN 'autorizada' WHEN n.rs < .94 THEN 'cancelada' WHEN n.rs < .98 THEN 'rascunho' ELSE 'rejeitada' END, 2, 1, 1,
  n.dt + time '11:00', n.pedido_id, c.id, n.t, n.t, lpad((n.i + 35000000000000)::text, 44, '0'),
  CASE WHEN n.rs < .94 THEN '1352600' || lpad(n.i::text, 8, '0') END, CASE WHEN n.rs < .94 THEN n.dt + time '11:00' END,
  md5(n.id::text || 'nf'), lower(n.num::text || ' ' || c.nome), n.dt + time '11:00', n.dt + time '11:00', true
FROM tn2 n JOIN cli c ON c.rn = n.cli;
INSERT INTO nota_itens (tenant_id, nota_id, ordem, item_id, codigo, descricao, ncm, cfop, unidade, quantidade, valor_unit, subtotal, origem)
SELECT '{{T}}', n.id, i.ordem, i.item_id, i.codigo, i.nome, '73181500', '5102', 'UN', i.q, i.vu, i.sub, 0 FROM tn2 n JOIN tpi i ON i.pedido_id = n.pedido_id;

-- ### movimentos de estoque
INSERT INTO estoque_movimentos (id, tenant_id, loja_id, item_id, tipo, quantidade, saldo_apos, custo_unit, origem, origem_id, origem_numero, descricao, created_at)
SELECT gen_random_uuid(), '{{T}}', (SELECT lojas[1 + tp.lojaidx] FROM ref), i.item_id, 'saida', i.q, 50 + (tp.i % 400), i.custo, 'venda', tp.id, tp.num,
  'Venda ' || tp.num, tp.dt + time '10:00'
FROM tpi i JOIN tp ON tp.id = i.pedido_id JOIN pedidos pd ON pd.id = tp.id AND pd.situacao_venda_id = (SELECT sit_venda[3] FROM ref);
INSERT INTO estoque_movimentos (id, tenant_id, loja_id, item_id, tipo, quantidade, saldo_apos, custo_unit, origem, descricao, created_at)
SELECT gen_random_uuid(), '{{T}}', (SELECT lojas[1 + g % 2] FROM ref), it.id, 'entrada', 20 + g % 80, 100 + g % 300, it.custo, 'compra', 'Compra carga',
  now() - ((g % 1095) || ' days')::interval
FROM generate_series(1, {{NITEM}} * 4) g JOIN it ON it.rn = 1 + g % {{NITEM}};

-- ### contadores de numeração (para a API continuar de onde a semeadura parou)
INSERT INTO contadores (tenant_id, entidade, valor)
SELECT '{{T}}', e, v FROM (
  SELECT 'orcamento:' || loja_id AS e, max(numero_orcamento) AS v FROM pedidos WHERE tenant_id = '{{T}}' GROUP BY loja_id
  UNION ALL SELECT 'venda:' || loja_id, max(numero_venda) FROM pedidos WHERE tenant_id = '{{T}}' GROUP BY loja_id
  UNION ALL SELECT 'lancamento:' || loja_id, max(numero) FROM lancamentos WHERE tenant_id = '{{T}}' GROUP BY loja_id
  UNION ALL SELECT papel, max(codigo) FROM pessoas WHERE tenant_id = '{{T}}' GROUP BY papel
  UNION ALL SELECT 'funcionario', max(codigo) FROM funcionarios WHERE tenant_id = '{{T}}') c WHERE v IS NOT NULL
ON CONFLICT (tenant_id, entidade) DO UPDATE SET valor = GREATEST(contadores.valor, EXCLUDED.valor);

-- ### analyze
ANALYZE pessoas, pessoa_enderecos, itens, item_lojas, pedidos, pedido_itens, pedido_parcelas, lancamentos, lancamento_baixas, notas_fiscais, nota_itens, estoque_movimentos;
