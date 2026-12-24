-- SPED-55: chave da loja que liga a apuração da ST (E200) e do DIFAL/FCP do destino (C101 e E300) na EFD ICMS/IPI.
-- Desligada, o arquivo sai como sempre. A imagem anterior não lê a coluna e o DEFAULT cobre os INSERTs dela.
-- +goose Up
ALTER TABLE fiscal_lojas ADD COLUMN efd_difal_st boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE fiscal_lojas DROP COLUMN efd_difal_st;
