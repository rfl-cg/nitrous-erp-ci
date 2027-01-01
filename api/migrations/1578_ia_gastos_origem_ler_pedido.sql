-- CRM-G07: a leitura de foto ou PDF de um pedido gasta IA e entra no mesmo teto diário (ia_gastos) com a origem «ler_pedido».
-- Não há tabela nova: o arquivo nunca é guardado (vive só na memória da requisição) e o custo já fica no razão do teto.
-- +goose Up
ALTER TABLE ia_gastos DROP CONSTRAINT ia_gastos_origem_check;
ALTER TABLE ia_gastos ADD CONSTRAINT ia_gastos_origem_check CHECK (origem IN ('assistente', 'voz', 'resumo', 'monitor', 'fachada', 'atendimento', 'ler_pedido'));

-- +goose Down
DELETE FROM ia_gastos WHERE origem = 'ler_pedido';
ALTER TABLE ia_gastos DROP CONSTRAINT ia_gastos_origem_check;
ALTER TABLE ia_gastos ADD CONSTRAINT ia_gastos_origem_check CHECK (origem IN ('assistente', 'voz', 'resumo', 'monitor', 'fachada', 'atendimento'));
