-- FIN-03: código de barras (44 dígitos, já conferido) do boleto ou da conta de consumo que a conta a pagar quita.
-- O formulário lê a linha digitável ou o código de barras e preenche vencimento, valor e banco; aqui fica o código
-- para o pagamento e a conciliação. Só dígitos; coluna sem FK, então não entra no teste de isolamento.

-- +goose Up
ALTER TABLE lancamentos ADD COLUMN codigo_barras text CHECK (codigo_barras IS NULL OR codigo_barras ~ '^[0-9]{44}$');

-- +goose Down
ALTER TABLE lancamentos DROP COLUMN codigo_barras;
