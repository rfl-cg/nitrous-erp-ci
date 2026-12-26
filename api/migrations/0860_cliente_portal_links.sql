-- CLI-01: portal do cliente. Um link seguro por cliente (128 bits; só o hash SHA-256 fica no banco), revogável, com validade e
-- último acesso. O cliente vê e baixa só o que é dele (boletos em aberto, notas, pedidos, vales), somente leitura.
-- A leitura entre empresas (o link chega sem empresa) passa por função SECURITY DEFINER no padrão de app_link_documento (0038):
-- o papel nitrous_sys não lê a tabela, só resolve o hash e registra o acesso.
-- +goose Up
CREATE TABLE cliente_portal_links (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  pessoa_id        uuid NOT NULL REFERENCES pessoas(id),
  token_hash       text NOT NULL UNIQUE CHECK (char_length(token_hash) = 64),
  escopo           text[] NOT NULL DEFAULT '{boletos,notas,pedidos,vales}'
                   CHECK (cardinality(escopo) > 0 AND escopo <@ ARRAY['boletos','notas','pedidos','vales']),
  expira_em        timestamptz NOT NULL,
  ultimo_acesso_em timestamptz,
  revogado_em      timestamptz,
  canal            text NOT NULL CHECK (canal IN ('email','whatsapp','manual')),
  destino          text NOT NULL DEFAULT '',
  lancamento_id    uuid REFERENCES lancamentos(id) ON DELETE SET NULL,
  criado_por_nome  text NOT NULL DEFAULT '',
  created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cliente_portal_links_pessoa ON cliente_portal_links (tenant_id, pessoa_id, created_at DESC);
ALTER TABLE cliente_portal_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE cliente_portal_links FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cliente_portal_links USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose StatementBegin
CREATE FUNCTION app_link_portal(p_hash text) RETURNS TABLE (o_tenant uuid, o_id uuid, o_pessoa uuid, o_escopo text[], o_expira timestamptz)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_hash IS NULL OR char_length(p_hash) <> 64 THEN RETURN; END IF;
  RETURN QUERY
    WITH u AS (
      UPDATE cliente_portal_links l SET ultimo_acesso_em = now()
       WHERE l.token_hash = p_hash AND l.revogado_em IS NULL AND l.expira_em > now()
         AND EXISTS (SELECT 1 FROM pessoas p WHERE p.id = l.pessoa_id AND p.tenant_id = l.tenant_id AND p.ativo AND p.deleted_at IS NULL)
       RETURNING l.tenant_id, l.id, l.pessoa_id, l.escopo, l.expira_em)
    SELECT u.tenant_id, u.id, u.pessoa_id, u.escopo, u.expira_em FROM u;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_link_portal(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_link_portal(text) TO nitrous_sys;

-- Cliente inativado ou excluído: os links dele deixam de valer (a função acima já recusa; isto deixa o estado visível na lista).
-- +goose StatementBegin
CREATE FUNCTION cliente_portal_revogar_inativo() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  UPDATE cliente_portal_links SET revogado_em = now() WHERE pessoa_id = NEW.id AND revogado_em IS NULL;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER pessoas_revoga_portal AFTER UPDATE OF ativo, deleted_at ON pessoas
  FOR EACH ROW WHEN (NEW.ativo = false OR NEW.deleted_at IS NOT NULL) EXECUTE FUNCTION cliente_portal_revogar_inativo();

-- +goose Down
DROP TRIGGER pessoas_revoga_portal ON pessoas;
DROP FUNCTION cliente_portal_revogar_inativo();
REVOKE ALL ON FUNCTION app_link_portal(text) FROM nitrous_sys;
DROP FUNCTION app_link_portal(text);
DROP TABLE cliente_portal_links;
