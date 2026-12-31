-- estoque-54: «Localização de estoque» (prateleira, corredor) no cadastro do item. A chave em Estoque › Configurações já
-- existia e não fazia nada. Coluna com padrão vazio: a versão anterior da aplicação segue gravando e lendo sem saber dela.
-- +goose Up
ALTER TABLE itens ADD COLUMN IF NOT EXISTS localizacao text NOT NULL DEFAULT '' CHECK (char_length(localizacao) <= 60);

-- A localização que as listas mostram: vazia enquanto a chave da empresa estiver desligada. Roda como quem chama (RLS).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_localizacao_estoque(p_item uuid) RETURNS text LANGUAGE sql STABLE AS $$
  SELECT CASE WHEN coalesce((SELECT config->'localizacao' = 'true'::jsonb FROM estoque_config), false)
    THEN coalesce((SELECT localizacao FROM itens WHERE id = p_item), '') ELSE '' END
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS app_localizacao_estoque(uuid);
ALTER TABLE itens DROP COLUMN IF EXISTS localizacao;
