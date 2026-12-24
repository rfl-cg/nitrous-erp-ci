-- EST-06 sobre o EST-01 (contagem cíclica, migration 0875): o dia da semana em que o aviso da rodada sai e, em cada produto sugerido, a posição
-- na rodada e a última contagem na hora do aceite (a marca «movimentou desde a contagem» compara o razão de estoque com essa data).
-- Nenhuma tabela nova: o motor, a configuração e a lista da rodada continuam sendo os do EST-01.
-- +goose Up
ALTER TABLE contagem_ciclica_config ADD COLUMN dia_semana smallint NOT NULL DEFAULT 1 CHECK (dia_semana BETWEEN 1 AND 7);
ALTER TABLE contagem_sugeridos ADD COLUMN posicao integer NOT NULL DEFAULT 0;
ALTER TABLE contagem_sugeridos ADD COLUMN contado_antes timestamptz;

-- +goose Down
ALTER TABLE contagem_sugeridos DROP COLUMN contado_antes;
ALTER TABLE contagem_sugeridos DROP COLUMN posicao;
ALTER TABLE contagem_ciclica_config DROP COLUMN dia_semana;
