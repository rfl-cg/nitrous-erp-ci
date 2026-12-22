-- +goose Up
-- ATENÇÃO (produção): os 9 CREATE INDEX (GIN) abaixo travam as escritas da tabela enquanto montam (sem CONCURRENTLY, pois a goose roda em transação).
-- No tamanho atual dos dados é rápido; veja docs/PRODUCAO.md.
-- BUSCA-01: motor de busca. app_norm tira acento e caixa no banco (o Postgres da casa não tem unaccent) e sustenta índices por
-- expressão; os índices trigram abaixo servem a busca por trecho (LIKE '%x%') e a tolerante a erro de digitação (word_similarity).

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_norm(t text) RETURNS text LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT AS $$
  SELECT lower(translate(t,
    'ÁÀÂÃÄÉÈÊËÍÌÎÏÓÒÔÕÖÚÙÛÜÇÑáàâãäéèêëíìîïóòôõöúùûüçñ',
    'AAAAAEEEEIIIIOOOOOUUUUCNaaaaaeeeeiiiiooooouuuucn'))
$$;
-- +goose StatementEnd

-- Documentos de venda e fiscais: só a coluna `busca` (normalizada pelo Go) ganha índice.
CREATE INDEX IF NOT EXISTS pedidos_busca_trgm ON pedidos USING gin (busca gin_trgm_ops);
CREATE INDEX IF NOT EXISTS devolucoes_busca_trgm ON devolucoes USING gin (busca gin_trgm_ops);
CREATE INDEX IF NOT EXISTS vales_compra_busca_trgm ON vales_compra USING gin (busca gin_trgm_ops);
CREATE INDEX IF NOT EXISTS notas_fiscais_busca_trgm ON notas_fiscais USING gin (busca gin_trgm_ops);
CREATE INDEX IF NOT EXISTS notas_compras_busca_trgm ON notas_compras USING gin (busca gin_trgm_ops);
CREATE INDEX IF NOT EXISTS notas_servico_busca_trgm ON notas_servico USING gin (busca gin_trgm_ops);

-- Listas que comparavam texto cru com ILIKE: passam a comparar app_norm(coluna) (sem acento).
CREATE INDEX IF NOT EXISTS lancamentos_descricao_trgm ON lancamentos USING gin (app_norm(coalesce(descricao, '')) gin_trgm_ops);
CREATE INDEX IF NOT EXISTS funcionarios_nome_trgm ON funcionarios USING gin (app_norm(coalesce(nome, '')) gin_trgm_ops);

-- +goose Down
DROP INDEX IF EXISTS funcionarios_nome_trgm;
DROP INDEX IF EXISTS lancamentos_descricao_trgm;
DROP INDEX IF EXISTS notas_servico_busca_trgm;
DROP INDEX IF EXISTS notas_compras_busca_trgm;
DROP INDEX IF EXISTS notas_fiscais_busca_trgm;
DROP INDEX IF EXISTS vales_compra_busca_trgm;
DROP INDEX IF EXISTS devolucoes_busca_trgm;
DROP INDEX IF EXISTS pedidos_busca_trgm;
DROP FUNCTION IF EXISTS app_norm(text);
