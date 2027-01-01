-- natureza-56: IBS/CBS só nas NFS-e de homologação, para testar (o leiaute 1.02 exige o grupo, E0855) sem mexer em nota de produção.
-- Nasce desligado e só o administrador liga.
--
-- Volta de imagem (PRODUCAO §14): a coluna tem padrão e o código anterior não a lê.
-- +goose Up
SET LOCAL lock_timeout = '10s';

ALTER TABLE nfse_lojas ADD COLUMN ibscbs_homologacao boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE nfse_lojas DROP COLUMN IF EXISTS ibscbs_homologacao;
