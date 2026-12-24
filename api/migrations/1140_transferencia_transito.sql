-- +goose Up
-- EST-02: transferência em dois passos (opt-in por empresa, `transferencia_transito` na config do estoque, desligada por padrão).
-- A saída baixa a origem e deixa a transferência «em_transito»; o recebimento na loja de destino dá a entrada e registra a divergência.
-- As antigas (e as feitas com o modo desligado) ficam `concluida`, exatamente como hoje. Sem tabela nova: nada de RLS ou FK novas.
ALTER TABLE transferencias
  ADD COLUMN situacao text NOT NULL DEFAULT 'concluida'
    CHECK (situacao IN ('concluida','em_transito','recebida','recebida_com_divergencia','cancelada')),
  ADD COLUMN recebida_em timestamptz,
  ADD COLUMN recebida_por uuid,
  ADD COLUMN recebida_por_nome text,
  ADD COLUMN resolucao_falta text CHECK (resolucao_falta IN ('perda','devolver_origem')),
  ADD COLUMN cancelada_em timestamptz;

ALTER TABLE transferencia_itens
  ADD COLUMN qtd_recebida numeric(14,3),
  ADD COLUMN divergencia_motivo text,
  -- lotes (OE-26) de que a mercadoria saiu: o recebimento dá a entrada nos mesmos lotes
  ADD COLUMN lotes jsonb;

CREATE INDEX transferencias_em_transito ON transferencias (tenant_id, loja_destino_id) WHERE situacao = 'em_transito';

-- +goose Down
DROP INDEX transferencias_em_transito;
ALTER TABLE transferencia_itens DROP COLUMN lotes, DROP COLUMN divergencia_motivo, DROP COLUMN qtd_recebida;
ALTER TABLE transferencias DROP COLUMN cancelada_em, DROP COLUMN resolucao_falta, DROP COLUMN recebida_por_nome, DROP COLUMN recebida_por, DROP COLUMN recebida_em, DROP COLUMN situacao;
