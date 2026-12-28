-- +goose Up
ALTER TABLE nota_eventos DROP CONSTRAINT nota_eventos_tipo_check;
ALTER TABLE nota_eventos ADD CONSTRAINT nota_eventos_tipo_check
  CHECK (tipo IN ('cancelamento', 'cancelamento_substituicao', 'carta_correcao'));

-- +goose Down
-- Mantém o histórico fiscal de eventos 110112 já registrados.
ALTER TABLE nota_eventos DROP CONSTRAINT nota_eventos_tipo_check;
ALTER TABLE nota_eventos ADD CONSTRAINT nota_eventos_tipo_check
  CHECK (tipo IN ('cancelamento', 'carta_correcao')) NOT VALID;
