-- CD-38: saúde dos clientes no console. O histórico de contatos é da plataforma (só o dono lê e grava) e some junto com a empresa.
-- A função devolve só datas, contagens e sim/não por empresa: nenhum nome, e-mail ou texto de quem usa o sistema.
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

-- A venda é conferida empresa a empresa (sem trazer os pedidos), só vale o certificado de loja ativa e só conta o erro de fila a
-- partir de p_erros_desde.
-- +goose StatementBegin
CREATE FUNCTION app_console_saude(p_erros_desde timestamptz)
RETURNS TABLE (tenant_id uuid, ultimo_acesso timestamptz, chamados_abertos integer, tem_venda boolean, certificado_ate timestamptz, fila_com_erro boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  WITH erros AS (
    SELECT m.tenant_id FROM msg_outbox m WHERE m.estado = 'morta' AND m.atualizado_em >= p_erros_desde
    UNION SELECT w.tenant_id FROM webhook_entregas w WHERE w.estado = 'falhou' AND NOT w.teste AND coalesce(w.ultima_tentativa_em, w.criado_em) >= p_erros_desde
    UNION SELECT e.tenant_id FROM evento_entregas e WHERE e.estado = 'falhou' AND e.proxima_em >= p_erros_desde
    UNION SELECT j.tenant_id FROM mkt_jobs j WHERE j.estado = 'falhou' AND coalesce(j.concluido_em, j.proxima_em) >= p_erros_desde
    UNION SELECT a.tenant_id FROM mkt_avisos a WHERE a.estado = 'falhou' AND coalesce(a.processado_em, a.proxima_em) >= p_erros_desde
    UNION SELECT k.tenant_id FROM mk_envios k WHERE k.situacao = 'erro' AND k.tentar_em >= p_erros_desde
    UNION SELECT n.tenant_id FROM notas_lote_itens n WHERE n.status = 'rejeitada' AND n.updated_at >= p_erros_desde
  )
  SELECT t.id,
    (SELECT max(u.ultimo_login) FROM users u WHERE u.tenant_id = t.id),
    (SELECT count(*)::integer FROM suporte_chamados c WHERE c.tenant_id = t.id AND c.estado = 'aberto'),
    EXISTS (SELECT 1 FROM pedidos p WHERE p.tenant_id = t.id AND p.etapa = 'venda' AND p.deleted_at IS NULL),
    (SELECT min(f.valido_ate) FROM fiscal_certificados f JOIN lojas l ON l.id = f.loja_id WHERE f.tenant_id = t.id AND l.ativo),
    EXISTS (SELECT 1 FROM erros x WHERE x.tenant_id = t.id)
  FROM tenants t
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_console_saude(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_saude(timestamptz) TO nitrous_sys;
SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_console_saude(timestamptz);
DROP TABLE plataforma_contatos;
