-- +goose Up
-- Assinatura presencial (VC-07 / LX-11): o cliente assina na tela do aparelho do vendedor. Mesma tabela do aceite por link (V-03).
-- `hash` continua sendo o do documento no servidor; `hash_cliente` é o do aparelho no momento do traço (auditoria).

ALTER TABLE assinaturas
  ADD COLUMN tipo         text NOT NULL DEFAULT 'link' CHECK (tipo IN ('link','presencial')),
  ADD COLUMN imagem       bytea,
  ADD COLUMN lat          numeric(9,6) CHECK (lat BETWEEN -90 AND 90),
  ADD COLUMN lng          numeric(9,6) CHECK (lng BETWEEN -180 AND 180),
  ADD COLUMN hash_cliente text,
  ADD COLUMN colhida_em   timestamptz,
  ADD COLUMN usuario_id   uuid,
  ADD CHECK ((lat IS NULL) = (lng IS NULL));

-- +goose Down
ALTER TABLE assinaturas DROP COLUMN tipo, DROP COLUMN imagem, DROP COLUMN lat, DROP COLUMN lng, DROP COLUMN hash_cliente, DROP COLUMN colhida_em, DROP COLUMN usuario_id;
