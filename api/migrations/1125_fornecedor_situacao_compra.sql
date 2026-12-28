-- COM-02: fornecedor em espera ou bloqueado para compras (só fornecedor usa; ERPNext on_hold).
-- Sem tabela nova: a RLS (tenant_isolation) e o teste de isolamento de `pessoas` já cobrem as colunas.

-- +goose Up
ALTER TABLE pessoas
  ADD COLUMN compra_situacao text NOT NULL DEFAULT 'liberado' CHECK (compra_situacao IN ('liberado', 'em_espera', 'bloqueado')),
  ADD COLUMN compra_motivo text CHECK (compra_motivo IS NULL OR length(compra_motivo) <= 300),
  ADD COLUMN compra_libera_em date;

-- +goose Down
ALTER TABLE pessoas DROP COLUMN compra_libera_em, DROP COLUMN compra_motivo, DROP COLUMN compra_situacao;
