-- FIS-05: Lucro Presumido paga IRPJ e CSLL por trimestre (Lei 9.430/1996, art. 5º) e Lucro Real a estimativa mensal (art. 6º); o CRT 3 não distingue.
-- Vazio = não informado (o calendário de obrigações segue como antes). Coluna em tabela que já tem RLS e FK composta: nada a acrescentar.

-- +goose Up
ALTER TABLE fiscal_lojas ADD COLUMN regime_lucro text NOT NULL DEFAULT '' CONSTRAINT fiscal_lojas_regime_lucro_chk CHECK (regime_lucro IN ('', 'presumido', 'real'));

-- +goose Down
ALTER TABLE fiscal_lojas DROP COLUMN regime_lucro;
