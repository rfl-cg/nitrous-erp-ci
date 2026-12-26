-- rtc-55: envio do IBS/CBS na NFS-e em PRODUÇÃO (Ato Conjunto RFB/CGIBS 4/2026, alterado pelo 7/2026). Nasce desligado em toda loja
-- e só o administrador liga; sem isso a emissão em produção com «emitir» continua recusada, como antes.
--
-- Volta de imagem (PRODUCAO §14): a coluna tem padrão e o código anterior não a lê.
-- +goose Up
SET LOCAL lock_timeout = '10s';

ALTER TABLE nfse_lojas ADD COLUMN ibscbs_producao boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE nfse_lojas DROP COLUMN IF EXISTS ibscbs_producao;
