-- +goose Up
-- REGRAS-78: o catálogo de campo passa a mandar o preço com as regras de preço; criar, alterar ou excluir uma regra sobe a versão
-- do catálogo, para a cópia do aparelho ser baixada de novo (mesma função das tabelas de preço, da 0092).
CREATE TRIGGER tabela_preco_regras_catalogo AFTER INSERT OR UPDATE OR DELETE ON tabela_preco_regras FOR EACH ROW EXECUTE FUNCTION app_catalogo_versao();

-- +goose Down
DROP TRIGGER tabela_preco_regras_catalogo ON tabela_preco_regras;
