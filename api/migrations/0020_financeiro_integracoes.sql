-- +goose Up
-- Etapa 4, F-04: integrações do Financeiro com Vendas, Compras e PDV. Venda e compra lançam e estornam os próprios
-- lançamentos; a baixa automática (confirmação automática da forma e recebimento no caixa) é marcada para poder ser
-- desfeita pelo sistema, ao contrário da baixa feita por uma pessoa, que bloqueia o estorno.
ALTER TABLE lancamento_baixas ADD COLUMN automatica boolean NOT NULL DEFAULT false;

-- Situação financeira e limite de crédito do cliente olham os recebimentos dele.
CREATE INDEX lancamentos_pessoa_idx ON lancamentos (tenant_id, pessoa_id) WHERE pessoa_id IS NOT NULL AND deleted_at IS NULL;

-- +goose Down
DROP INDEX lancamentos_pessoa_idx;
ALTER TABLE lancamento_baixas DROP COLUMN automatica;
