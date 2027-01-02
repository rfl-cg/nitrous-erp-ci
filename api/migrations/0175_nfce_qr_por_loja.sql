-- +goose Up
ALTER TABLE fiscal_lojas
  ADD COLUMN nfce_qr_versao_homologacao smallint NOT NULL DEFAULT 2 CHECK (nfce_qr_versao_homologacao IN (2, 3)),
  ADD COLUMN nfce_qr_versao_producao smallint NOT NULL DEFAULT 2 CHECK (nfce_qr_versao_producao IN (2, 3));

-- +goose Down
ALTER TABLE fiscal_lojas
  DROP COLUMN nfce_qr_versao_homologacao,
  DROP COLUMN nfce_qr_versao_producao;
