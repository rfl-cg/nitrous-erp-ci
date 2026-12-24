-- +goose Up
CREATE TABLE politica_ia (
 tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
 sujeito_tipo text NOT NULL CHECK (sujeito_tipo IN ('empresa','grupo','usuario','loja')),
 sujeito_id uuid NOT NULL,
 modulos text[], modulos_negados text[], canais text[], canais_negados text[],
 propor text[], propor_negados text[], campos jsonb NOT NULL DEFAULT '{}',
 retencao_dias integer CHECK (retencao_dias BETWEEN 1 AND 365),
 teto_grupo_dia bigint CHECK (teto_grupo_dia IS NULL OR (teto_grupo_dia >= 0 AND sujeito_tipo='grupo')),
 teto_grupo_mes bigint CHECK (teto_grupo_mes IS NULL OR (teto_grupo_mes >= 0 AND sujeito_tipo='grupo')),
 PRIMARY KEY (tenant_id,sujeito_tipo,sujeito_id),
 CHECK (sujeito_tipo <> 'empresa' OR sujeito_id=tenant_id)
);
ALTER TABLE politica_ia ENABLE ROW LEVEL SECURITY;
ALTER TABLE politica_ia FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON politica_ia USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON politica_ia TO nitrous_app;
GRANT SELECT ON politica_ia TO nitrous_sys;
CREATE POLICY sys_ler ON politica_ia FOR SELECT TO nitrous_sys USING (true);
CREATE TRIGGER politica_ia_versao AFTER INSERT OR UPDATE OR DELETE ON politica_ia FOR EACH ROW EXECUTE FUNCTION app_politica_sobe();
ALTER TABLE ia_conversas ADD COLUMN perfil_hash text NOT NULL DEFAULT '';
ALTER TABLE ia_mensagens ADD COLUMN perfil_hash text NOT NULL DEFAULT '';
SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE ia_mensagens DROP COLUMN perfil_hash;
ALTER TABLE ia_conversas DROP COLUMN perfil_hash;
DROP TABLE politica_ia;
