-- CON-01e: a Getnet informa o custo da antecipação por resumo de vendas (RV) e parcela, não por venda. A liquidação guarda o custo e o
-- Financeiro o reparte entre as parcelas do resumo, proporcional ao valor bruto (bruto_rv é o bruto do resumo, a base quando as vendas chegam em arquivos diferentes). Sem tabela nova: a RLS de cartao_liquidacoes já cobre a coluna.
-- +goose Up
ALTER TABLE cartao_liquidacoes ADD COLUMN encargos numeric(14,2) NOT NULL DEFAULT 0 CHECK (encargos >= 0);
ALTER TABLE cartao_liquidacoes ADD COLUMN bruto_rv numeric(14,2) NOT NULL DEFAULT 0 CHECK (bruto_rv >= 0);

-- +goose Down
ALTER TABLE cartao_liquidacoes DROP COLUMN IF EXISTS bruto_rv;
ALTER TABLE cartao_liquidacoes DROP COLUMN IF EXISTS encargos;
