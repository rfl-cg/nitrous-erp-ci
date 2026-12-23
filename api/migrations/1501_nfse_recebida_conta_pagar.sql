-- +goose Up
-- NFSR-01: a conta a pagar de uma NFS-e recebida (notas_compras, tipo 'nfse') é um lançamento de origem 'nfse_recebida' (origem_id = a nota),
-- no mesmo mecanismo da nota fiscal avulsa (origem 'nota'): sincroniza, estorna ao descartar a nota e aparece em «Ver no financeiro».
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','transferencia','conta_fixa','devolucao','nota','devolucao_compra','antecipacao_parcial','adiantamento','nfse_recebida'));

-- +goose Down
UPDATE lancamentos SET origem = 'manual', origem_id = NULL,
  observacao = concat_ws(E'\n', nullif(observacao, ''), 'Rollback NFSR-01: origem NFS-e recebida, id ' || origem_id::text),
  updated_at = now()
WHERE origem = 'nfse_recebida';
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check
  CHECK (origem IN ('manual','venda','compra','transferencia','conta_fixa','devolucao','nota','devolucao_compra','antecipacao_parcial','adiantamento'));
