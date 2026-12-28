-- gestaoclick-63: as contas em aberto do GestãoClick mais antigas que o corte (ou desmarcadas na revisão) entram só no histórico,
-- como «em aberto no GestãoClick, não conferida»: fora de saldos, avisos de atraso, cobrança, crédito, fluxo de caixa e DRE.
-- +goose Up
ALTER TABLE migracao_gc_historico DROP CONSTRAINT migracao_gc_historico_tipo_check;
ALTER TABLE migracao_gc_historico ADD CONSTRAINT migracao_gc_historico_tipo_check
  CHECK (tipo IN ('venda', 'orcamento', 'compra', 'nfe', 'nfce', 'nfse', 'nfe_entrada', 'recebimento', 'pagamento', 'receber_aberto', 'pagar_aberto'));
-- quando a migração deixou o registro: mudou depois no Nitrous, rodar de novo não passa por cima
ALTER TABLE migracao_gc_ids ADD COLUMN marca timestamptz;
-- a prévia roda em segundo plano, na mesma fila da execução (uma prévia e uma migração por vez na empresa)
ALTER TABLE migracao_gc_execucoes ADD COLUMN tipo text NOT NULL DEFAULT 'migracao' CHECK (tipo IN ('migracao', 'previa'));
ALTER TABLE migracao_gc_execucoes ADD COLUMN resultado jsonb;
DROP INDEX migracao_gc_execucoes_ativa;
CREATE UNIQUE INDEX migracao_gc_execucoes_ativa ON migracao_gc_execucoes (tenant_id, tipo) WHERE status IN ('pendente', 'executando');

-- +goose Down
DELETE FROM migracao_gc_execucoes WHERE tipo = 'previa';
DROP INDEX migracao_gc_execucoes_ativa;
CREATE UNIQUE INDEX migracao_gc_execucoes_ativa ON migracao_gc_execucoes (tenant_id) WHERE status IN ('pendente', 'executando');
ALTER TABLE migracao_gc_execucoes DROP COLUMN resultado;
ALTER TABLE migracao_gc_execucoes DROP COLUMN tipo;
ALTER TABLE migracao_gc_ids DROP COLUMN marca;
DELETE FROM migracao_gc_historico WHERE tipo IN ('receber_aberto', 'pagar_aberto');
ALTER TABLE migracao_gc_historico DROP CONSTRAINT migracao_gc_historico_tipo_check;
ALTER TABLE migracao_gc_historico ADD CONSTRAINT migracao_gc_historico_tipo_check
  CHECK (tipo IN ('venda', 'orcamento', 'compra', 'nfe', 'nfce', 'nfse', 'nfe_entrada', 'recebimento', 'pagamento'));
