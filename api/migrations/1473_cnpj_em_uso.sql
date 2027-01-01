-- EMP-03: o CNPJ de uma empresa nova não pode estar em outra. A conferência precisa enxergar todas as empresas, que o papel da aplicação
-- (RLS) não vê: a função abaixo devolve só verdadeiro ou falso, sem expor linha alguma. A comparação ignora pontuação e caixa.
-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_cnpj_em_uso(p_cnpj text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT EXISTS (SELECT 1 FROM lojas WHERE upper(regexp_replace(coalesce(cnpj, ''), '[^0-9A-Za-z]', '', 'g')) = upper(regexp_replace(coalesce(p_cnpj, ''), '[^0-9A-Za-z]', '', 'g')))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_cnpj_em_uso(text) FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN GRANT EXECUTE ON FUNCTION app_cnpj_em_uso(text) TO nitrous_app; END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION app_cnpj_em_uso(text);
