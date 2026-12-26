-- gestaoclick-63: as contas em aberto do GestãoClick mais antigas que o corte (ou desmarcadas na revisão) entram só no histórico,
-- como «em aberto no GestãoClick, não conferida»: fora de saldos, avisos de atraso, cobrança, crédito, fluxo de caixa e DRE.
-- +goose Up
ALTER TABLE migracao_gc_historico DROP CONSTRAINT migracao_gc_historico_tipo_check;
ALTER TABLE migracao_gc_historico ADD CONSTRAINT migracao_gc_historico_tipo_check
  CHECK (tipo IN ('venda', 'orcamento', 'compra', 'nfe', 'nfce', 'nfse', 'nfe_entrada', 'recebimento', 'pagamento', 'receber_aberto', 'pagar_aberto'));

-- +goose Down
DELETE FROM migracao_gc_historico WHERE tipo IN ('receber_aberto', 'pagar_aberto');
ALTER TABLE migracao_gc_historico DROP CONSTRAINT migracao_gc_historico_tipo_check;
ALTER TABLE migracao_gc_historico ADD CONSTRAINT migracao_gc_historico_tipo_check
  CHECK (tipo IN ('venda', 'orcamento', 'compra', 'nfe', 'nfce', 'nfse', 'nfe_entrada', 'recebimento', 'pagamento'));
