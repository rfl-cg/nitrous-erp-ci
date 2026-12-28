-- +goose Up
-- S-02: a API deixa de usar o superusuário nos fluxos sem tenant (login, OAuth, links públicos).
-- O papel nitrous_sys NÃO é superusuário e NÃO ignora o RLS: ele só enxerga entre empresas o que as policies
-- "sys_*" abaixo liberam, só nas colunas e comandos listados. O superusuário fica para as migrations e para o
-- ajuste da senha deste papel na subida da API (db.PrepararPapelSys).
-- O papel nasce sem login e sem senha; a API define LOGIN e a senha a partir de NITROUS_DATABASE_SYS_URL.

-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_sys') THEN
    CREATE ROLE nitrous_sys NOLOGIN;
  END IF;
  ALTER ROLE nitrous_sys NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION NOINHERIT;
  EXECUTE format('GRANT CONNECT ON DATABASE %I TO nitrous_sys', current_database());
END $$;
-- +goose StatementEnd

GRANT USAGE ON SCHEMA public TO nitrous_sys;

-- ---------- Leitura entre empresas (login, sessão, chave de API, OAuth) ----------
-- Cada tabela: SELECT limitado às colunas que o fluxo lê + policy sys_ler. O tenant_isolation continua valendo
-- para os demais papéis; as policies abaixo só se aplicam a nitrous_sys.
GRANT SELECT ON users, user_lojas, refresh_tokens, oauth_concessoes, oauth_codigos, oauth_tokens, oauth_clients TO nitrous_sys;
GRANT SELECT (id, permissoes) ON grupos_acesso TO nitrous_sys;
GRANT SELECT (id, nome, ativo) ON lojas TO nitrous_sys;
GRANT SELECT (user_id, ativo, hora_entrada, inicio_almoco, fim_almoco, hora_saida, dias_permitidos, deleted_at) ON funcionarios TO nitrous_sys;
GRANT SELECT (id, tenant_id, loja_id, nome, prefixo, hash, escopos, created_by, revoked_at) ON api_keys TO nitrous_sys;

-- Escrita: só as colunas que o fluxo muda (o FOR UPDATE do login e do OAuth também pede o privilégio de UPDATE).
GRANT UPDATE (ultimo_login) ON users TO nitrous_sys;
GRANT INSERT, UPDATE (revoked_at) ON refresh_tokens TO nitrous_sys;
GRANT UPDATE (last_used_at) ON api_keys TO nitrous_sys;
GRANT UPDATE (last_used_at, revoked_at) ON oauth_concessoes TO nitrous_sys;
GRANT UPDATE (used_at) ON oauth_codigos TO nitrous_sys;
GRANT INSERT, UPDATE (used_at) ON oauth_tokens TO nitrous_sys;
GRANT INSERT ON oauth_clients TO nitrous_sys;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['users','user_lojas','refresh_tokens','oauth_concessoes','oauth_codigos','oauth_tokens','grupos_acesso','lojas','funcionarios','api_keys'] LOOP
    EXECUTE format('CREATE POLICY sys_ler ON %I FOR SELECT TO nitrous_sys USING (true)', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['users','refresh_tokens','api_keys','oauth_concessoes','oauth_codigos','oauth_tokens'] LOOP
    EXECUTE format('CREATE POLICY sys_atualizar ON %I FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true)', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['refresh_tokens','oauth_tokens'] LOOP
    EXECUTE format('CREATE POLICY sys_inserir ON %I FOR INSERT TO nitrous_sys WITH CHECK (true)', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- ---------- Links públicos: só a resolução token → empresa, sem abrir as tabelas ----------
-- SECURITY DEFINER (dono = quem roda as migrations, que passa por cima do RLS): devolvem apenas (tenant, id).
-- O resto da requisição roda como nitrous_app, já dentro da empresa do link.
-- +goose StatementBegin
CREATE FUNCTION app_link_documento(p_tabela text, p_token text) RETURNS TABLE (tenant_id uuid, id uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_token IS NULL OR p_token = '' THEN RETURN; END IF;
  IF p_tabela = 'pedidos' THEN
    RETURN QUERY SELECT t.tenant_id, t.id FROM pedidos t WHERE t.token = p_token AND t.deleted_at IS NULL;
  ELSIF p_tabela = 'ordens_servico' THEN
    RETURN QUERY SELECT t.tenant_id, t.id FROM ordens_servico t WHERE t.token = p_token AND t.deleted_at IS NULL;
  ELSIF p_tabela = 'notas_fiscais' THEN
    RETURN QUERY SELECT t.tenant_id, t.id FROM notas_fiscais t WHERE t.token = p_token AND t.deleted_at IS NULL;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_link_cotacao(p_token text) RETURNS TABLE (tenant_id uuid, id uuid, nome text)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_token IS NULL OR p_token = '' THEN RETURN; END IF;
  RETURN QUERY SELECT f.tenant_id, f.id, p.nome FROM cotacao_fornecedores f JOIN pessoas p ON p.id = f.fornecedor_id
    JOIN cotacoes c ON c.id = f.cotacao_id WHERE f.token = p_token AND c.deleted_at IS NULL;
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_link_documento(text, text), app_link_cotacao(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_link_documento(text, text), app_link_cotacao(text) TO nitrous_sys;

-- ---------- S-02 item 2: clientes OAuth são globais e só o nitrous_sys os usa ----------
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON oauth_clients FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
REVOKE ALL ON FUNCTION app_link_documento(text, text), app_link_cotacao(text) FROM nitrous_sys;
DROP FUNCTION app_link_cotacao(text);
DROP FUNCTION app_link_documento(text, text);
-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['users','user_lojas','refresh_tokens','oauth_concessoes','oauth_codigos','oauth_tokens','grupos_acesso','lojas','funcionarios','api_keys'] LOOP
    EXECUTE format('DROP POLICY sys_ler ON %I', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['users','refresh_tokens','api_keys','oauth_concessoes','oauth_codigos','oauth_tokens'] LOOP
    EXECUTE format('DROP POLICY sys_atualizar ON %I', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['refresh_tokens','oauth_tokens'] LOOP
    EXECUTE format('DROP POLICY sys_inserir ON %I', t);
  END LOOP;
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    GRANT SELECT, INSERT, UPDATE, DELETE ON oauth_clients TO nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM nitrous_sys;
REVOKE USAGE ON SCHEMA public FROM nitrous_sys;
