-- CD-10 (72C): o console precisa saber quem está isento de cobrança para a receita recorrente. O motor de cobrança já grava isso em
-- tenants.cobranca_status (R13: «nenhuma» numa assinatura ativa é empresa isenta). A função devolve só o id e a situação.
-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_console_tenants_cobranca() RETURNS TABLE (id uuid, cobranca_status text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.id, t.cobranca_status FROM tenants t
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_console_tenants_cobranca() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_tenants_cobranca() TO nitrous_sys;

-- +goose Down
DROP FUNCTION app_console_tenants_cobranca();
