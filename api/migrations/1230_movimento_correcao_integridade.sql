-- EST-03: marca o movimento gerado pelo «Gerar ajuste» do relatório Integridade do estoque. O relatório não conta esses movimentos na
-- soma do razão (o ajuste muda saldo e razão no mesmo valor); a marca vem de um campo explícito, nunca do texto da observação.
-- +goose Up
ALTER TABLE estoque_movimentos ADD COLUMN correcao_integridade boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE estoque_movimentos DROP COLUMN correcao_integridade;
