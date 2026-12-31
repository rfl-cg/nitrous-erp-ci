-- CAT-01: catálogo público. O vendedor gera, a partir de Produtos, um link (e um PDF) com os preços de uma tabela para mandar ao
-- cliente. O link guarda só o hash do token (SHA-256), expira e pode ser revogado. Os filtros são um JSON validado pelo service.
-- A leitura sem empresa (o cliente abre o link) passa por app_catalogo_publico, SECURITY DEFINER, que devolve só (empresa, id) de um
-- catálogo ativo e dentro da validade (padrão de app_link_documento, 0038); o resto roda como nitrous_app, já dentro da empresa.
-- +goose Up
CREATE TABLE catalogos_publicos (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome        text NOT NULL DEFAULT '',
  token_hash  text NOT NULL UNIQUE CHECK (token_hash ~ '^[0-9a-f]{64}$'),
  filtros     jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(filtros) = 'object'),
  com_contato boolean NOT NULL DEFAULT false,
  valido_ate  timestamptz NOT NULL,
  revogado_em timestamptz,
  criado_por  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX catalogos_publicos_tenant_idx ON catalogos_publicos (tenant_id, created_at DESC);
CREATE INDEX catalogos_publicos_criado_por_idx ON catalogos_publicos (tenant_id, criado_por); -- serve à FK composta de criado_por
ALTER TABLE catalogos_publicos ENABLE ROW LEVEL SECURITY;
ALTER TABLE catalogos_publicos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON catalogos_publicos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- +goose StatementBegin
CREATE FUNCTION app_catalogo_publico(p_hash text) RETURNS TABLE (tenant_id uuid, id uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_hash IS NULL OR p_hash = '' THEN RETURN; END IF;
  RETURN QUERY SELECT c.tenant_id, c.id FROM catalogos_publicos c
    WHERE c.token_hash = p_hash AND c.revogado_em IS NULL AND c.valido_ate > now();
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_catalogo_publico(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_catalogo_publico(text) TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
REVOKE ALL ON FUNCTION app_catalogo_publico(text) FROM nitrous_sys;
DROP FUNCTION app_catalogo_publico(text);
DROP TABLE catalogos_publicos;
