-- +goose Up
-- VALE-03: validade opcional do vale-compra. NULL = sem validade (todos os vales de antes ficam assim, regra 11).
-- O prazo padrão fica no JSON de vendas_config (vale_validade_dias, como a validade do orçamento), não em coluna.
-- Vale vencido não paga venda e não perde o saldo; prorrogar é uma ação com permissão e auditoria.
ALTER TABLE vales_compra ADD COLUMN validade date;

-- A rotina diária procura, por empresa, os vales com saldo que vencem nos próximos dias (aviso no sino).
CREATE INDEX vales_compra_validade_idx ON vales_compra (tenant_id, validade) WHERE validade IS NOT NULL AND ativo AND saldo > 0;

-- +goose Down
DROP INDEX IF EXISTS vales_compra_validade_idx;
ALTER TABLE vales_compra DROP COLUMN validade;
