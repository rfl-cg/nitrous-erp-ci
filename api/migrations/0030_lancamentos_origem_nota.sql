-- +goose Up
-- F-04b: nota fiscal avulsa (sem venda) gera as próprias contas no Financeiro, com origem 'nota' e origem_id da nota.
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check CHECK (origem IN ('manual','venda','compra','caixa','transferencia','conta_fixa','devolucao','nota'));

-- +goose Down
ALTER TABLE lancamentos DROP CONSTRAINT lancamentos_origem_check;
ALTER TABLE lancamentos ADD CONSTRAINT lancamentos_origem_check CHECK (origem IN ('manual','venda','compra','caixa','transferencia','conta_fixa','devolucao'));
