-- CD-38: saúde dos clientes no console. O histórico de contatos é da plataforma (só o dono lê e grava) e some junto com a empresa.
-- A função devolve só datas e contagens por empresa: nenhum nome, e-mail ou texto de quem usa o sistema.
-- +goose Up
SET LOCAL lock_timeout = '10s';
CREATE TABLE plataforma_contatos (
  id              uuid PRIMARY KEY,
  empresa_id      uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
  resumo          text NOT NULL CHECK (length(resumo) BETWEEN 10 AND 1000),
  proximo_contato date,
  autor_id        uuid NOT NULL,
  autor_email     text NOT NULL,
  criado_em       timestamptz NOT NULL
);
CREATE INDEX plataforma_contatos_empresa ON plataforma_contatos (empresa_id, criado_em DESC);
ALTER TABLE plataforma_contatos ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_contatos FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_contatos FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_contatos FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_contatos FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT ON plataforma_contatos TO nitrous_sys;

-- +goose StatementBegin
CREATE FUNCTION app_console_saude() RETURNS TABLE (tenant_id uuid, ultimo_acesso timestamptz, chamados_abertos integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.id,
    (SELECT max(u.ultimo_login) FROM users u WHERE u.tenant_id = t.id),
    (SELECT count(*)::integer FROM suporte_chamados c WHERE c.tenant_id = t.id AND c.estado = 'aberto')
  FROM tenants t
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_console_saude() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_saude() TO nitrous_sys;
SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_console_saude();
DROP TABLE plataforma_contatos;
