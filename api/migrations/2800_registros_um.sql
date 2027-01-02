-- REG-05: um registro só, pelo identificador, para o detalhe da central. SECURITY INVOKER: a RLS vale como na lista, e os filtros
-- (as lojas da pessoa) são os mesmos de app_registros_sql.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_registros_um(p_fonte text, p_id uuid, f jsonb)
RETURNS TABLE (fonte text, id uuid, quando timestamptz, empresa uuid, loja uuid, ator_tipo text, ator_id uuid, canal text, objeto_tipo text, objeto uuid,
  area text, acao text, gravidade text, resultado text, codigo_erro text, operacao text, operacao_origem text)
LANGUAGE plpgsql STABLE SET search_path = public, pg_temp AS $fn$
BEGIN
  RETURN QUERY EXECUTE 'SELECT fonte, id, quando, empresa, loja, ator_tipo, ator_id, canal, objeto_tipo, objeto, area, acao, gravidade, resultado, codigo_erro, operacao, coalesce(operacao_origem, '''') FROM ('
    || app_registros_sql(p_fonte, f) || ') t WHERE t.id = $1 LIMIT 1' USING p_id;
END $fn$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_registros_um(text, uuid, jsonb) FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    GRANT EXECUTE ON FUNCTION app_registros_um(text, uuid, jsonb) TO nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION app_registros_um(text, uuid, jsonb);
