-- LX-06b: a leitura da fachada na Prospecção gasta IA e entra no mesmo teto diário (ia_gastos) com a origem «fachada».
-- +goose Up
ALTER TABLE ia_gastos DROP CONSTRAINT ia_gastos_origem_check;
ALTER TABLE ia_gastos ADD CONSTRAINT ia_gastos_origem_check CHECK (origem IN ('assistente', 'voz', 'resumo', 'monitor', 'fachada'));

-- +goose Down
DELETE FROM ia_gastos WHERE origem = 'fachada';
ALTER TABLE ia_gastos DROP CONSTRAINT ia_gastos_origem_check;
ALTER TABLE ia_gastos ADD CONSTRAINT ia_gastos_origem_check CHECK (origem IN ('assistente', 'voz', 'resumo', 'monitor'));
