-- +goose Up
-- PERM-21 (permissoes-v2.md §15): contexto por grupo (horário, rede, canal) e as redes conhecidas da empresa. Nada vale sem o módulo «config»
-- em «ativo» (acesso_config.modo): em compat o contexto fica guardado e ignorado.
ALTER TABLE grupos_acesso ADD COLUMN contexto jsonb NOT NULL DEFAULT '{}'::jsonb
  CHECK (jsonb_typeof(contexto) = 'object' AND pg_column_size(contexto) <= 4096);

CREATE TABLE redes_conhecidas (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome       text NOT NULL CHECK (char_length(nome) BETWEEN 2 AND 80),
  cidrs      text[] NOT NULL CHECK (cardinality(cidrs) BETWEEN 1 AND 50),
  loja_id    uuid REFERENCES lojas(id) ON DELETE CASCADE,
  criado_em  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);
CREATE INDEX redes_conhecidas_loja_idx ON redes_conhecidas (tenant_id, loja_id);

ALTER TABLE redes_conhecidas ENABLE ROW LEVEL SECURITY;
ALTER TABLE redes_conhecidas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON redes_conhecidas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON redes_conhecidas TO nitrous_app;
-- a leitura da sessão (todas as requisições) roda como nitrous_sys: só lê
GRANT SELECT (tenant_id, cidrs, loja_id) ON redes_conhecidas TO nitrous_sys;
GRANT SELECT (contexto) ON grupos_acesso TO nitrous_sys;
CREATE POLICY sys_ler ON redes_conhecidas FOR SELECT TO nitrous_sys USING (true);

ALTER TABLE refresh_tokens ADD COLUMN app text NOT NULL DEFAULT '' CHECK(app IN ('', 'campo'));
CREATE TRIGGER grupos_contexto_politica AFTER UPDATE OF contexto ON grupos_acesso
  FOR EACH ROW WHEN (OLD.contexto IS DISTINCT FROM NEW.contexto) EXECUTE FUNCTION app_politica_sobe();
CREATE TRIGGER redes_politica AFTER INSERT OR UPDATE OR DELETE ON redes_conhecidas
  FOR EACH ROW EXECUTE FUNCTION app_politica_sobe();
SELECT app_fk_tenant();

-- +goose Down
DROP TRIGGER grupos_contexto_politica ON grupos_acesso;
ALTER TABLE refresh_tokens DROP COLUMN app;
DROP TABLE redes_conhecidas;
ALTER TABLE grupos_acesso DROP COLUMN contexto;
