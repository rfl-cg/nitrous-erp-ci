-- sped-58: chave da loja que põe na EFD ICMS/IPI o estoque escriturado (bloco K, registro K200).
-- Desligada, o arquivo sai como sempre. A imagem anterior não lê a coluna e o DEFAULT cobre os INSERTs dela.
-- +goose Up
SET LOCAL lock_timeout = '10s';
ALTER TABLE fiscal_lojas ADD COLUMN efd_bloco_k boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE fiscal_lojas DROP COLUMN efd_bloco_k;
