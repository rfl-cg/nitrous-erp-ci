-- aviso-62: o último envio de um problema do Sentry foi por ele ter voltado (regressão). Sem isto, quem é resolvido e volta entre duas
-- leituras seria engolido pela deduplicação, e avisado de novo a cada rodada enquanto o Sentry o chamasse de «regredido».
-- A imagem anterior não lê a coluna.
-- +goose Up
SET LOCAL lock_timeout = '10s';
ALTER TABLE plataforma_alertas ADD COLUMN regredido boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE plataforma_alertas DROP COLUMN regredido;
