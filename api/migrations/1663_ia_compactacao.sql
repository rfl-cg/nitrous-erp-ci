-- +goose Up
-- Bloco assinado devolvido pela Anthropic. O resumo em texto continua portátil entre provedores.
ALTER TABLE ia_conversas ADD COLUMN resumo_bloco text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE ia_conversas DROP COLUMN resumo_bloco;
