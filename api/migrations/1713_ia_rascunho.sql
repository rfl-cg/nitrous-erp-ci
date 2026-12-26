-- +goose Up
CREATE TABLE politica_ia_rascunhos (
 tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
 sujeito_tipo text NOT NULL CHECK (sujeito_tipo IN ('empresa','grupo','usuario')),
 sujeito_id uuid NOT NULL,
 versao bigint NOT NULL,
 dados jsonb NOT NULL,
 PRIMARY KEY(tenant_id,sujeito_tipo,sujeito_id)
);
ALTER TABLE politica_ia_rascunhos ENABLE ROW LEVEL SECURITY;
ALTER TABLE politica_ia_rascunhos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON politica_ia_rascunhos USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());
GRANT SELECT,INSERT,UPDATE,DELETE ON politica_ia_rascunhos TO nitrous_app;
-- politica_ia e os rascunhos apontam para grupo ou loja pelo par (tipo, id), sem FK: ao apagar o sujeito, as linhas saem juntas
-- +goose StatementBegin
CREATE FUNCTION app_politica_ia_orfa() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 DELETE FROM politica_ia WHERE tenant_id=OLD.tenant_id AND sujeito_tipo=TG_ARGV[0] AND sujeito_id=OLD.id;
 DELETE FROM politica_ia_rascunhos WHERE tenant_id=OLD.tenant_id AND sujeito_tipo=TG_ARGV[0] AND sujeito_id=OLD.id;
 RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER grupos_acesso_ia_orfa AFTER DELETE ON grupos_acesso FOR EACH ROW EXECUTE FUNCTION app_politica_ia_orfa('grupo');
SELECT app_fk_tenant();
-- +goose Down
DROP TRIGGER grupos_acesso_ia_orfa ON grupos_acesso;
DROP FUNCTION app_politica_ia_orfa();
DROP TABLE politica_ia_rascunhos;
