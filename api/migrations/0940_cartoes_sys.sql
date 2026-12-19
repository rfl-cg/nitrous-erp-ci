-- CON-01: a rotina diária que traz o arquivo da Stone não tem empresa de partida. O papel nitrous_sys não lê as tabelas: só
-- descobre, por esta função, quais empresas têm conexão da Stone ativa (padrão de app_mp_empresas).
-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_stone_empresas() RETURNS TABLE (o_tenant uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT DISTINCT tenant_id FROM integracoes_conexoes WHERE provedor = 'stone' AND estado IN ('conectada', 'erro')
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_stone_empresas() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_stone_empresas() TO nitrous_sys;

-- +goose Down
DROP FUNCTION app_stone_empresas();
