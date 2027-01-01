-- LX-14b: o atraso médio histórico do aging lê as baixas dos últimos 12 meses por data; sem índice varre a tabela inteira.

-- +goose Up
CREATE INDEX lancamento_baixas_data_idx ON lancamento_baixas (tenant_id, data) WHERE estornada_em IS NULL;

-- +goose Down
DROP INDEX IF EXISTS lancamento_baixas_data_idx;
