-- ALC-02: alçada de venda. A mesma tabela de regras (OE-19) ganha o tipo 'venda' com duas réguas por loja: o valor total
-- (limite, já existente) e o desconto médio (limite_desconto, em %). Em venda uma das duas basta; compra e pagamento seguem
-- exigindo o valor. Desligada por padrão: sem regra, ou com a regra desligada, a venda segue como sempre.

-- +goose Up
ALTER TABLE alcada_regras DROP CONSTRAINT IF EXISTS alcada_regras_tipo_check;
ALTER TABLE alcada_regras DROP CONSTRAINT IF EXISTS alcada_regras_limite_check;
ALTER TABLE alcada_regras ALTER COLUMN limite DROP NOT NULL;
ALTER TABLE alcada_regras ADD COLUMN limite_desconto numeric(5,2);
ALTER TABLE alcada_regras ADD CONSTRAINT alcada_regras_tipo_check CHECK (tipo IN ('compra', 'pagamento', 'venda'));
ALTER TABLE alcada_regras ADD CONSTRAINT alcada_regras_limite_check CHECK (limite IS NULL OR limite > 0);
ALTER TABLE alcada_regras ADD CONSTRAINT alcada_regras_desconto_check CHECK (limite_desconto IS NULL OR (limite_desconto > 0 AND limite_desconto <= 100));
ALTER TABLE alcada_regras ADD CONSTRAINT alcada_regras_reguas_check CHECK (
  CASE WHEN tipo = 'venda' THEN limite IS NOT NULL OR limite_desconto IS NOT NULL
       ELSE limite IS NOT NULL AND limite_desconto IS NULL END);

ALTER TABLE aprovacoes ADD COLUMN desconto numeric(6,2) NOT NULL DEFAULT 0; -- desconto médio (%) visto pelo aprovador: a aprovação só cobre desconto até ele
ALTER TABLE aprovacoes DROP CONSTRAINT IF EXISTS aprovacoes_tipo_check;
ALTER TABLE aprovacoes ADD CONSTRAINT aprovacoes_tipo_check CHECK (tipo IN ('compra', 'pagamento', 'venda'));

-- +goose Down
DELETE FROM aprovacoes WHERE tipo = 'venda';
DELETE FROM alcada_regras WHERE tipo = 'venda';
ALTER TABLE aprovacoes DROP COLUMN desconto;
ALTER TABLE aprovacoes DROP CONSTRAINT aprovacoes_tipo_check;
ALTER TABLE aprovacoes ADD CONSTRAINT aprovacoes_tipo_check CHECK (tipo IN ('compra', 'pagamento'));
ALTER TABLE alcada_regras DROP CONSTRAINT alcada_regras_reguas_check, DROP CONSTRAINT alcada_regras_desconto_check,
  DROP CONSTRAINT alcada_regras_limite_check, DROP CONSTRAINT alcada_regras_tipo_check;
ALTER TABLE alcada_regras DROP COLUMN limite_desconto;
ALTER TABLE alcada_regras ALTER COLUMN limite SET NOT NULL;
ALTER TABLE alcada_regras ADD CONSTRAINT alcada_regras_tipo_check CHECK (tipo IN ('compra', 'pagamento'));
ALTER TABLE alcada_regras ADD CONSTRAINT alcada_regras_limite_check CHECK (limite > 0);
