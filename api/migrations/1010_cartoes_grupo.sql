-- CON-01c: a Rede paga por resumo de vendas (RV) e informa o pagamento num arquivo separado do das vendas (EEFI). A venda guarda o
-- resumo a que pertence (grupo) para que o pagamento do resumo marque as parcelas como pagas. Sem tabela nova: a RLS e o isolamento
-- de cartao_transacoes já cobrem a coluna.
-- +goose Up
ALTER TABLE cartao_transacoes ADD COLUMN grupo text NOT NULL DEFAULT '';
CREATE INDEX cartao_transacoes_grupo ON cartao_transacoes (tenant_id, adquirente, grupo) WHERE grupo <> '';

-- +goose Down
DROP INDEX IF EXISTS cartao_transacoes_grupo;
ALTER TABLE cartao_transacoes DROP COLUMN IF EXISTS grupo;
