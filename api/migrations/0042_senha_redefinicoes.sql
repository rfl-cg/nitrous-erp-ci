-- +goose Up
-- "Esqueci a senha": link de uso único, guardado só como hash. O usuário é global no login (e-mail único), mas cada
-- usuário pertence a uma empresa; por isso a tabela é de negócio comum, com tenant_id, RLS e FK composta. O fluxo
-- anônimo usa SysTx, como o login, e confere o tenant do usuário ao gravar.

CREATE TABLE senha_redefinicoes (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash   text NOT NULL UNIQUE,
  expires_at   timestamptz NOT NULL,
  usado_em     timestamptz,
  revogado_em  timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now()
);
-- no máximo um link valendo por usuário: pedir de novo revoga o anterior (e dois pedidos juntos não passam)
CREATE UNIQUE INDEX senha_redefinicoes_ativa_uq ON senha_redefinicoes (user_id) WHERE usado_em IS NULL AND revogado_em IS NULL;
CREATE INDEX ON senha_redefinicoes (tenant_id, user_id);

ALTER TABLE senha_redefinicoes ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON senha_redefinicoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- O nitrous_sys (sem tenant) só resolve token -> (empresa, usuário), por esta função SECURITY DEFINER (dono = quem roda
-- as migrations, que passa pelo RLS), no padrão de app_link_documento (0038). Devolve só links ainda não usados nem
-- revogados; a validade é conferida por quem chama. Todas as escritas rodam como nitrous_app, já na empresa do usuário.
-- +goose StatementBegin
CREATE FUNCTION app_senha_link(p_hash text) RETURNS TABLE (tenant_id uuid, user_id uuid, expires_at timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_hash IS NULL OR p_hash = '' THEN RETURN; END IF;
  RETURN QUERY SELECT r.tenant_id, r.user_id, r.expires_at FROM senha_redefinicoes r
    WHERE r.token_hash = p_hash AND r.usado_em IS NULL AND r.revogado_em IS NULL;
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_senha_link(text) FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_sys') THEN
    GRANT EXECUTE ON FUNCTION app_senha_link(text) TO nitrous_sys;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION app_senha_link(text);
DROP TABLE senha_redefinicoes;
