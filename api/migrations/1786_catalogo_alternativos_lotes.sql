-- +goose Up
-- ALT-01b: o catálogo de campo leva os alternativos do item e as validades dos lotes; o delta precisa saber quando o vínculo muda ou
-- quando a validade de um lote é corrigida. Toca o item (app_catalogo_toca, 0092). Saldo de lote não entra: a mesma transação já muda
-- item_lojas, e a venda não pode disputar a linha do produto (0093).

-- +goose StatementBegin
CREATE FUNCTION app_catalogo_alternativo() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP <> 'INSERT' THEN
    PERFORM app_catalogo_toca(OLD.item_id);
    PERFORM app_catalogo_toca(OLD.alternativo_id);
  END IF;
  IF TG_OP <> 'DELETE' THEN
    PERFORM app_catalogo_toca(NEW.item_id);
    PERFORM app_catalogo_toca(NEW.alternativo_id);
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_catalogo_validade() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM app_catalogo_toca(NEW.item_id);
  RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER item_alternativos_catalogo AFTER INSERT OR UPDATE OR DELETE ON item_alternativos
  FOR EACH ROW EXECUTE FUNCTION app_catalogo_alternativo();
CREATE TRIGGER item_lotes_catalogo AFTER UPDATE ON item_lotes
  FOR EACH ROW WHEN (OLD.validade IS DISTINCT FROM NEW.validade) EXECUTE FUNCTION app_catalogo_validade();

-- +goose Down
DROP TRIGGER item_lotes_catalogo ON item_lotes;
DROP TRIGGER item_alternativos_catalogo ON item_alternativos;
DROP FUNCTION app_catalogo_validade();
DROP FUNCTION app_catalogo_alternativo();
