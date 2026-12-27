-- INT-00: Central de integrações. Arcabouço genérico para as integrações novas (Mercado Pago, Melhor Envio, Serasa…): conexão por
-- empresa, credenciais CIFRADAS (cofre com subchave «nitrous-integracoes»), atividade e sugestões. O Mercado Livre (mkt_*) e o Banco
-- Inter (banco_api_conexoes) NÃO usam estas tabelas: a Central só os lê, por adaptador. Plano: docs/modulos/integracoes.md §3.
-- A caixa de avisos (webhook) e a fila de jobs do plano entram com o primeiro conector que as use (MP-01), cada um com a sua migration.
-- +goose Up
CREATE TABLE integracoes_conexoes (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  provedor       text NOT NULL CHECK (provedor ~ '^[a-z][a-z0-9_]{1,29}$'),
  apelido        text NOT NULL DEFAULT '',
  loja_id        uuid REFERENCES lojas(id),
  ext_conta_id   text NOT NULL DEFAULT '',
  ambiente       text NOT NULL DEFAULT 'producao' CHECK (ambiente IN ('producao', 'sandbox')),
  estado         text NOT NULL DEFAULT 'conectada' CHECK (estado IN ('conectada', 'reconectar', 'erro', 'desconectada')),
  escopos        text[] NOT NULL DEFAULT '{}',
  conectada_em   timestamptz NOT NULL DEFAULT now(),
  ultima_sync_em timestamptz,
  erro_codigo    text NOT NULL DEFAULT '',
  erro_msg       text NOT NULL DEFAULT '',
  config         jsonb NOT NULL DEFAULT '{}',
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now()
);
-- Uma conexão ativa por provedor e conta externa (a desconectada libera).
CREATE UNIQUE INDEX integracoes_conexoes_ext_uq ON integracoes_conexoes (tenant_id, provedor, ext_conta_id) WHERE estado <> 'desconectada';
CREATE INDEX integracoes_conexoes_prov ON integracoes_conexoes (tenant_id, provedor);
ALTER TABLE integracoes_conexoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE integracoes_conexoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON integracoes_conexoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON integracoes_conexoes TO nitrous_app;

-- Segredos: nunca em claro. «ultimos4» é só o que a tela mostra para a pessoa reconhecer a chave.
CREATE TABLE integracoes_credenciais (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conexao_id uuid NOT NULL REFERENCES integracoes_conexoes(id) ON DELETE CASCADE,
  campo      text NOT NULL CHECK (campo ~ '^[a-z][a-z0-9_]{1,29}$'),
  cifrado    bytea NOT NULL,
  ultimos4   text NOT NULL DEFAULT '',
  expira_em  timestamptz,
  versao     int NOT NULL DEFAULT 1,
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (conexao_id, campo)
);
ALTER TABLE integracoes_credenciais ENABLE ROW LEVEL SECURITY;
ALTER TABLE integracoes_credenciais FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON integracoes_credenciais USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON integracoes_credenciais TO nitrous_app;

-- Atividade mostrada na gaveta. Sem credencial e sem corpo de aviso.
CREATE TABLE integracoes_eventos (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conexao_id uuid REFERENCES integracoes_conexoes(id) ON DELETE CASCADE,
  provedor   text NOT NULL,
  em         timestamptz NOT NULL DEFAULT now(),
  tipo       text NOT NULL,
  resultado  text NOT NULL DEFAULT 'ok' CHECK (resultado IN ('ok', 'aviso', 'falhou')),
  resumo     text NOT NULL,
  ref        text NOT NULL DEFAULT ''
);
CREATE INDEX integracoes_eventos_prov ON integracoes_eventos (tenant_id, provedor, em DESC);
ALTER TABLE integracoes_eventos ENABLE ROW LEVEL SECURITY;
ALTER TABLE integracoes_eventos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON integracoes_eventos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON integracoes_eventos TO nitrous_app;

-- «Sugerir integração» (e «Avisar-me» das que estão em breve). Linha da empresa de quem enviou; quem administra o PRODUTO
-- lê entre empresas só pela função abaixo.
CREATE TABLE integracoes_sugestoes (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  user_id       uuid, -- sem FK de propósito: a FK composta anularia o tenant_id ao apagar o usuário
  tipo          text NOT NULL DEFAULT 'sugestao' CHECK (tipo IN ('sugestao', 'interesse')),
  nome          text NOT NULL,
  para_que      text NOT NULL DEFAULT '',
  importancia   text NOT NULL DEFAULT 'media' CHECK (importancia IN ('baixa', 'media', 'alta')),
  email_retorno text NOT NULL DEFAULT '',
  criado_em     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX integracoes_sugestoes_em ON integracoes_sugestoes (criado_em DESC);
ALTER TABLE integracoes_sugestoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE integracoes_sugestoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON integracoes_sugestoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT ON integracoes_sugestoes TO nitrous_app;

-- Administração do produto (entre empresas). O nitrous_sys não lê as tabelas; só executa estas duas funções, e o service só as
-- chama para quem está na lista NITROUS_ADMIN_PRODUTO_EMAILS (nunca o administrador de uma empresa).
-- +goose StatementBegin
CREATE FUNCTION app_integracoes_sugestoes_admin(p_limite int) RETURNS TABLE (
  o_id uuid, o_empresa text, o_tipo text, o_nome text, o_para_que text, o_importancia text, o_email_retorno text, o_usuario text, o_criado_em timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT s.id, coalesce(t.nome, ''), s.tipo, s.nome, s.para_que, s.importancia, s.email_retorno, coalesce(u.nome, ''), s.criado_em
  FROM integracoes_sugestoes s JOIN tenants t ON t.id = s.tenant_id LEFT JOIN users u ON u.id = s.user_id
  ORDER BY s.criado_em DESC LIMIT greatest(least(p_limite, 500), 1)
$$;
-- +goose StatementEnd

-- Aviso no sino de quem administra o produto: uma linha por pessoa da lista (e-mail), na empresa dela.
-- +goose StatementBegin
CREATE FUNCTION app_integracoes_avisar_admin(p_emails text[], p_sugestao uuid, p_titulo text, p_texto text) RETURNS int
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE n int;
BEGIN
  INSERT INTO notificacoes (id, tenant_id, user_id, evento_id, aviso, categoria, importancia, titulo, texto, link, ocorrida_em)
  SELECT gen_random_uuid(), u.tenant_id, u.id, p_sugestao, 'integracao_sugerida', 'sistema', 'info', left(p_titulo, 200), left(p_texto, 500),
         '/configuracoes/integracoes', now()
  FROM users u WHERE u.ativo AND lower(u.email) = ANY (SELECT lower(e) FROM unnest(p_emails) e)
  ON CONFLICT (user_id, evento_id) DO NOTHING;
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n;
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_integracoes_sugestoes_admin(int), app_integracoes_avisar_admin(text[], uuid, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_integracoes_sugestoes_admin(int), app_integracoes_avisar_admin(text[], uuid, text, text) TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_integracoes_avisar_admin(text[], uuid, text, text);
DROP FUNCTION app_integracoes_sugestoes_admin(int);
DROP TABLE integracoes_sugestoes;
DROP TABLE integracoes_eventos;
DROP TABLE integracoes_credenciais;
DROP TABLE integracoes_conexoes;
