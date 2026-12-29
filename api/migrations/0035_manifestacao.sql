-- +goose Up
ALTER TABLE notas_compras ADD COLUMN manifestacao_evento jsonb, ADD COLUMN manifestacao_protocolo text, ADD COLUMN manifestacao_resposta text, ADD COLUMN manifestacao_pendente text, ADD COLUMN manifestacao_desde timestamptz;
ALTER TABLE fiscal_lojas ADD COLUMN distribuicao_estado jsonb NOT NULL DEFAULT '{}';
-- +goose Down
ALTER TABLE notas_compras DROP COLUMN manifestacao_evento, DROP COLUMN manifestacao_protocolo, DROP COLUMN manifestacao_resposta, DROP COLUMN manifestacao_pendente, DROP COLUMN manifestacao_desde;
ALTER TABLE fiscal_lojas DROP COLUMN distribuicao_estado;
