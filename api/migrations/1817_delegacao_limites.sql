-- +goose Up
-- PERM-25b: a delegação pode levar limites próprios, sempre menores que os do delegante. Vazio = os do delegante, como antes.
ALTER TABLE delegacoes ADD COLUMN limites jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(limites) = 'object');
-- A consulta de sessão passa a devolver os limites (a versão anterior do servidor só lê as colunas que já pedia).
DROP FUNCTION app_delegacoes_vigentes(uuid, timestamptz);
-- +goose StatementBegin
CREATE FUNCTION app_delegacoes_vigentes(para uuid, agora timestamptz) RETURNS TABLE(id uuid, tenant_id uuid, de_usuario_id uuid, de_nome text, acoes text[], fim timestamptz, limites jsonb)
LANGUAGE sql SECURITY DEFINER STABLE SET search_path=pg_catalog,public AS $$
 SELECT d.id, d.tenant_id, d.de_usuario_id, u.nome, d.acoes, d.fim, d.limites FROM delegacoes d JOIN users u ON u.id = d.de_usuario_id AND u.tenant_id = d.tenant_id
 WHERE d.para_usuario_id = para AND d.revogada_em IS NULL AND d.inicio <= agora AND d.fim > agora ORDER BY d.inicio, d.id
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_delegacoes_vigentes(uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_delegacoes_vigentes(uuid, timestamptz) TO nitrous_sys;

-- +goose Down
DROP FUNCTION app_delegacoes_vigentes(uuid, timestamptz);
-- +goose StatementBegin
CREATE FUNCTION app_delegacoes_vigentes(para uuid, agora timestamptz) RETURNS TABLE(id uuid, tenant_id uuid, de_usuario_id uuid, de_nome text, acoes text[], fim timestamptz)
LANGUAGE sql SECURITY DEFINER STABLE SET search_path=pg_catalog,public AS $$
 SELECT d.id, d.tenant_id, d.de_usuario_id, u.nome, d.acoes, d.fim FROM delegacoes d JOIN users u ON u.id = d.de_usuario_id AND u.tenant_id = d.tenant_id
 WHERE d.para_usuario_id = para AND d.revogada_em IS NULL AND d.inicio <= agora AND d.fim > agora ORDER BY d.inicio, d.id
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_delegacoes_vigentes(uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_delegacoes_vigentes(uuid, timestamptz) TO nitrous_sys;
ALTER TABLE delegacoes DROP COLUMN limites;
