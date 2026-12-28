-- +goose Up
-- Saúde da conexão gravada em segundo plano (e-mail por Gmail/Outlook, Mercado Pago, frete, cartões): o sucesso e a falha chegam ao
-- banco fora de ordem. «saude_em» é o instante do fato que decidiu o estado; uma gravação de fato mais antigo não o desfaz.
-- Sem tabela nova: a RLS e a FK composta já valem.
ALTER TABLE integracoes_conexoes ADD COLUMN saude_em timestamptz;

-- +goose Down
ALTER TABLE integracoes_conexoes DROP COLUMN saude_em;
