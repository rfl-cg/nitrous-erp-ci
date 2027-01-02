-- +goose Up
CREATE TABLE aprovacao_links (
 tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
 aprovacao_id uuid NOT NULL REFERENCES aprovacoes(id),
 usuario_id uuid NOT NULL REFERENCES users(id),
 nivel int NOT NULL,
 token_hash bytea PRIMARY KEY CHECK(octet_length(token_hash)=32),
 expira_em timestamptz NOT NULL,
 usado_em timestamptz, revogado_em timestamptz
);
CREATE INDEX aprovacao_links_pedido ON aprovacao_links(tenant_id,aprovacao_id);
ALTER TABLE aprovacao_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE aprovacao_links FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON aprovacao_links USING(tenant_id=app_tenant()) WITH CHECK(tenant_id=app_tenant());
GRANT SELECT,INSERT,UPDATE ON aprovacao_links TO nitrous_app;
-- +goose StatementBegin
CREATE FUNCTION app_aprovacao_link(h bytea) RETURNS TABLE(empresa uuid,pedido uuid,pessoa uuid)
LANGUAGE sql SECURITY DEFINER STABLE SET search_path=pg_catalog,public AS $$
 SELECT l.tenant_id,l.aprovacao_id,l.usuario_id FROM aprovacao_links l JOIN aprovacoes a ON (a.tenant_id,a.id,a.nivel)=(l.tenant_id,l.aprovacao_id,l.nivel)
 WHERE l.token_hash=h AND l.expira_em>now() AND l.usado_em IS NULL AND l.revogado_em IS NULL AND a.estado='pendente' AND a.expira_em>now()
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_aprovacao_link(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_aprovacao_link(bytea) TO nitrous_sys;
-- +goose StatementBegin
CREATE FUNCTION app_revoga_aprovacao_links() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE aprovacao_links SET revogado_em=now() WHERE aprovacao_id=NEW.id AND usado_em IS NULL AND revogado_em IS NULL;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER revoga_aprovacao_links AFTER UPDATE OF estado,nivel ON aprovacoes FOR EACH ROW WHEN(OLD.estado='pendente' AND (NEW.estado<>OLD.estado OR NEW.nivel<>OLD.nivel)) EXECUTE FUNCTION app_revoga_aprovacao_links();
SELECT app_fk_tenant();
-- +goose Down
DROP TRIGGER revoga_aprovacao_links ON aprovacoes;
DROP FUNCTION app_revoga_aprovacao_links(),app_aprovacao_link(bytea);
DROP TABLE aprovacao_links;
