-- nfse102-56: leiaute 1.02 da NFS-e nacional (NT 009), escolhido por loja e por ambiente. Nasce desligado (vale o 1.01) e só o
-- administrador liga.
--
-- Volta de imagem (PRODUCAO §14): as colunas têm padrão e o código anterior não as lê.
-- +goose Up
SET LOCAL lock_timeout = '10s';

ALTER TABLE nfse_lojas
    ADD COLUMN leiaute102_homologacao boolean NOT NULL DEFAULT false,
    ADD COLUMN leiaute102_producao boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE nfse_lojas DROP COLUMN IF EXISTS leiaute102_homologacao, DROP COLUMN IF EXISTS leiaute102_producao;
