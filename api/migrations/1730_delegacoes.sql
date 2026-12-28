-- +goose Up
-- PERM-25: delegação temporária (permissoes-v2.md §18). Tudo desligado: só vale em empresa com acesso_config.modo {"delegacao":"ativo"}.
CREATE TABLE delegacoes (
 id uuid PRIMARY KEY,
 tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
 de_usuario_id uuid NOT NULL REFERENCES users(id),
 para_usuario_id uuid NOT NULL REFERENCES users(id),
 acoes text[] NOT NULL CHECK (cardinality(acoes) BETWEEN 1 AND 50),
 motivo text NOT NULL CHECK (char_length(motivo) BETWEEN 3 AND 300),
 inicio timestamptz NOT NULL,
 fim timestamptz NOT NULL,
 criada_por uuid NOT NULL REFERENCES users(id),
 criada_em timestamptz NOT NULL DEFAULT now(),
 revogada_em timestamptz,
 revogada_por uuid REFERENCES users(id),
 avisou_inicio_em timestamptz,
 avisou_fim_em timestamptz,
 CHECK (de_usuario_id <> para_usuario_id),
 CHECK (fim > inicio),
 CHECK (fim - inicio <= interval '30 days')
);
CREATE INDEX delegacoes_para ON delegacoes(tenant_id, para_usuario_id, fim);
CREATE INDEX delegacoes_de ON delegacoes(tenant_id, de_usuario_id, fim);
CREATE INDEX delegacoes_criada_por ON delegacoes(tenant_id, criada_por);
CREATE INDEX delegacoes_revogada_por ON delegacoes(tenant_id, revogada_por) WHERE revogada_por IS NOT NULL;
ALTER TABLE delegacoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE delegacoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON delegacoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE ON delegacoes TO nitrous_app;

-- A trilha: a ação feita por uma delegação grava qual (audit_log.via_delegacao).
ALTER TABLE audit_log ADD COLUMN via_delegacao uuid;

-- O nitrous_sys lê as delegações vigentes da pessoa na consulta de sessão (sem empresa), só as dela.
-- +goose StatementBegin
CREATE FUNCTION app_delegacoes_vigentes(para uuid, agora timestamptz) RETURNS TABLE(id uuid, tenant_id uuid, de_usuario_id uuid, de_nome text, acoes text[], fim timestamptz)
LANGUAGE sql SECURITY DEFINER STABLE SET search_path=pg_catalog,public AS $$
 SELECT d.id, d.tenant_id, d.de_usuario_id, u.nome, d.acoes, d.fim FROM delegacoes d JOIN users u ON u.id = d.de_usuario_id AND u.tenant_id = d.tenant_id
 WHERE d.para_usuario_id = para AND d.revogada_em IS NULL AND d.inicio <= agora AND d.fim > agora ORDER BY d.inicio, d.id
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_delegacoes_vigentes(uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_delegacoes_vigentes(uuid, timestamptz) TO nitrous_sys;

-- A rotina de avisos descobre as empresas com delegação que começou ou terminou sem aviso.
-- +goose StatementBegin
CREATE FUNCTION app_delegacoes_a_avisar(agora timestamptz) RETURNS SETOF uuid
LANGUAGE sql SECURITY DEFINER STABLE SET search_path=pg_catalog,public AS $$
 SELECT DISTINCT tenant_id FROM delegacoes WHERE revogada_em IS NULL AND ((inicio <= agora AND avisou_inicio_em IS NULL) OR (fim <= agora AND avisou_fim_em IS NULL))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_delegacoes_a_avisar(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_delegacoes_a_avisar(timestamptz) TO nitrous_sys;
SELECT app_fk_tenant();
-- +goose Down
DROP FUNCTION app_delegacoes_a_avisar(timestamptz), app_delegacoes_vigentes(uuid, timestamptz);
ALTER TABLE audit_log DROP COLUMN via_delegacao;
DROP TABLE delegacoes;
