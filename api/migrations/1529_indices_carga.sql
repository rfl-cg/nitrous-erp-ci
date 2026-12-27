-- +goose NO TRANSACTION
-- +goose Up
-- D-09: índices para os caminhos lentos achados no teste de carga com volume real (docs/modulos/d09-carga-indices.md).
-- Só índices: nenhuma tabela, coluna ou regra muda. Todos começam por tenant_id (a RLS filtra por ele) e são parciais ou
-- cobrem as colunas lidas (INCLUDE) para o Postgres fazer varredura só no índice nas somas e contagens do painel e das listas.
-- Custo: cada índice a mais pesa um pouco na gravação; os tamanhos medidos estão no relatório.
-- CONCURRENTLY, fora de transação (como a 1490 e a 1536): em produção as escritas de pedidos, lançamentos, baixas e notas não esperam a montagem.
-- Se uma montagem for interrompida, o índice fica INVÁLIDO e o IF NOT EXISTS o pularia: apague-o (DROP INDEX <nome>) e rode a migration de novo.
CREATE INDEX CONCURRENTLY IF NOT EXISTS lancamentos_pessoa_receber_idx ON lancamentos (tenant_id, pessoa_id) INCLUDE (situacao_id, vencimento) WHERE tipo = 'receber' AND deleted_at IS NULL AND cancelado_em IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS lancamentos_resumo_idx ON lancamentos (tenant_id, tipo, vencimento) INCLUDE (loja_id, situacao_id, pessoa_id, valor, juros, desconto, valor_pago) WHERE deleted_at IS NULL AND cancelado_em IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS lancamento_baixas_saldo_idx ON lancamento_baixas (tenant_id, conta_id) INCLUDE (lancamento_id, valor, juros, multa, desconto, tarifa, created_at) WHERE estornada_em IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS pedidos_venda_resumo_idx ON pedidos (tenant_id, loja_id, data_venda) INCLUDE (situacao_venda_id, total, cliente_id, vendedor_id) WHERE deleted_at IS NULL AND etapa = 'venda';
CREATE INDEX CONCURRENTLY IF NOT EXISTS pedidos_orcamento_resumo_idx ON pedidos (tenant_id, loja_id, data_orcamento) INCLUDE (situacao_orcamento_id, total, etapa, cliente_id, vendedor_id) WHERE deleted_at IS NULL AND numero_orcamento IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS notas_fiscais_resumo_idx ON notas_fiscais (tenant_id, loja_id, modelo, emissao) INCLUDE (status, total) WHERE deleted_at IS NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS notas_fiscais_resumo_idx;
DROP INDEX CONCURRENTLY IF EXISTS pedidos_orcamento_resumo_idx;
DROP INDEX CONCURRENTLY IF EXISTS pedidos_venda_resumo_idx;
DROP INDEX CONCURRENTLY IF EXISTS lancamento_baixas_saldo_idx;
DROP INDEX CONCURRENTLY IF EXISTS lancamentos_resumo_idx;
DROP INDEX CONCURRENTLY IF EXISTS lancamentos_pessoa_receber_idx;
