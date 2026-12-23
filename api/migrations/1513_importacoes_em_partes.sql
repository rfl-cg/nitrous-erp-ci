-- V-02b (revisão): a importação de pedidos confirma em partes (um commit por parte, sem segurar a numeração por minutos). O cursor
-- (documentos processados) e o total ficam na própria importação; opcoes guarda as escolhas do assistente (renumerar na sequência).
-- O estado «importando» já existe (migration 0590, mesmo motor de importação).
-- +goose Up
ALTER TABLE importacoes ADD COLUMN processadas int NOT NULL DEFAULT 0;
ALTER TABLE importacoes ADD COLUMN total_documentos int NOT NULL DEFAULT 0;
ALTER TABLE importacoes ADD COLUMN opcoes jsonb NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE importacoes DROP COLUMN opcoes, DROP COLUMN total_documentos, DROP COLUMN processadas;
