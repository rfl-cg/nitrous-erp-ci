-- CD-08 a CD-14: console do dono, fase 2 (negócio). Docs: docs/modulos/console-dono.md §3 «F2».
-- Regra desta migration: o nitrous_sys NÃO ganha nenhum GRANT novo em tabela de empresa. Toda leitura entre empresas passa por função
-- SECURITY DEFINER com colunas fixas, que devolve só contagens e estados (nunca cliente final, token, URL, e-mail ou texto livre, exceto a
-- fila de suporte, que é o que a própria empresa escreveu ao reportar um problema). O nitrous_app não executa nenhuma função app_console_*.
-- +goose Up

-- ---------- CD-14: fila de suporte («Reportar problema») ----------
-- Tabelas DA EMPRESA (tenant_id + RLS): a empresa vê só os próprios chamados e as respostas que recebeu. O console lê e responde
-- apenas pelas funções app_console_suporte_* do fim deste arquivo.
CREATE TABLE suporte_chamados (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  numero         bigint GENERATED ALWAYS AS IDENTITY,
  user_id        uuid NOT NULL REFERENCES users(id),
  autor_nome     text NOT NULL,
  autor_email    text NOT NULL,
  origem_id      text NOT NULL DEFAULT '', -- id do relato no navegador: reenviar o mesmo relato não abre outro chamado
  assunto        text NOT NULL,
  estado         text NOT NULL DEFAULT 'aberto' CHECK (estado IN ('aberto', 'respondido', 'resolvido')),
  created_at     timestamptz NOT NULL DEFAULT now(),
  atualizado_em  timestamptz NOT NULL DEFAULT now(),
  resolvido_em   timestamptz
);
CREATE UNIQUE INDEX suporte_chamados_origem_uq ON suporte_chamados (tenant_id, origem_id) WHERE origem_id <> '';
CREATE INDEX suporte_chamados_lista ON suporte_chamados (tenant_id, user_id, created_at DESC);
CREATE INDEX suporte_chamados_estado ON suporte_chamados (estado, atualizado_em DESC);

CREATE TABLE suporte_mensagens (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  chamado_id  uuid NOT NULL REFERENCES suporte_chamados(id) ON DELETE CASCADE,
  autor       text NOT NULL CHECK (autor IN ('empresa', 'plataforma')),
  autor_nome  text NOT NULL DEFAULT '',
  texto       text NOT NULL CHECK (length(texto) BETWEEN 1 AND 4000),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX suporte_mensagens_chamado ON suporte_mensagens (tenant_id, chamado_id, created_at);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['suporte_chamados', 'suporte_mensagens'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd
-- o ALTER DEFAULT PRIVILEGES da 0003 daria tudo ao nitrous_app: a empresa só acrescenta e lê (quem altera o estado do chamado é o console, por função)
REVOKE ALL ON suporte_chamados, suporte_mensagens FROM nitrous_app;
GRANT SELECT, INSERT ON suporte_chamados, suporte_mensagens TO nitrous_app;

SELECT app_fk_tenant();

-- ---------- CD-14: avisos da plataforma (faixa no ERP) ----------
-- Tabela da PLATAFORMA (sem tenant_id, de propósito, como plataforma_auditoria): só o nitrous_sys acessa. A empresa lê os avisos
-- que lhe cabem pela função app_avisos_plataforma(), que usa a empresa da própria sessão (não aceita parâmetro).
CREATE TABLE plataforma_avisos (
  id           uuid PRIMARY KEY,
  titulo       text NOT NULL CHECK (length(titulo) BETWEEN 3 AND 120),
  texto        text NOT NULL CHECK (length(texto) BETWEEN 3 AND 600),
  nivel        text NOT NULL CHECK (nivel IN ('info', 'atencao', 'manutencao')),
  inicia_em    timestamptz NOT NULL,
  termina_em   timestamptz NOT NULL CHECK (termina_em > inicia_em),
  alvo         text NOT NULL CHECK (alvo IN ('todas', 'algumas')),
  empresas     uuid[] NOT NULL DEFAULT '{}', -- sem FK de propósito: a lista é do dono, não pertence a nenhuma empresa
  criado_por   text NOT NULL,
  criado_em    timestamptz NOT NULL DEFAULT now(),
  encerrado_em timestamptz
);
CREATE INDEX plataforma_avisos_vigencia ON plataforma_avisos (termina_em DESC);

REVOKE ALL ON plataforma_avisos FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_avisos FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE plataforma_avisos ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_avisos FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_avisos FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
GRANT SELECT, INSERT, UPDATE ON plataforma_avisos TO nitrous_sys;

-- Avisos em vigor para a empresa da sessão (app.tenant_id). Sem tenant na sessão, não devolve nada.
-- +goose StatementBegin
CREATE FUNCTION app_avisos_plataforma() RETURNS TABLE (id uuid, titulo text, texto text, nivel text, inicia_em timestamptz, termina_em timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT a.id, a.titulo, a.texto, a.nivel, a.inicia_em, a.termina_em FROM plataforma_avisos a
  WHERE app_tenant() IS NOT NULL AND a.encerrado_em IS NULL AND now() >= a.inicia_em AND now() < a.termina_em
    AND (a.alvo = 'todas' OR app_tenant() = ANY (a.empresas))
  ORDER BY a.inicia_em DESC LIMIT 5
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_avisos_plataforma() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_avisos_plataforma() TO nitrous_app;

-- ---------- CD-14: notas internas por empresa ----------
-- Tabela da PLATAFORMA (sem tenant_id, como plataforma_avisos): a empresa nunca lê nem sabe. empresa_id sem FK de propósito (a nota sobrevive à empresa).
CREATE TABLE plataforma_notas (
  id          uuid PRIMARY KEY,
  empresa_id  uuid NOT NULL,
  texto       text NOT NULL CHECK (length(texto) BETWEEN 3 AND 2000),
  criado_por  text NOT NULL,
  criado_em   timestamptz NOT NULL DEFAULT now(),
  apagado_em  timestamptz
);
CREATE INDEX plataforma_notas_empresa ON plataforma_notas (empresa_id, criado_em DESC);
REVOKE ALL ON plataforma_notas FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_notas FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE plataforma_notas ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_notas FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_notas FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
GRANT SELECT, INSERT, UPDATE ON plataforma_notas TO nitrous_sys;

-- ---------- Funções de leitura do console (só o nitrous_sys executa) ----------

-- CD-08: funil de cadastro. Coorte = empresas criadas desde p_desde; cada etapa conta quem chegou nela depois de ter passado pelas anteriores.
-- «Voltou» = entrou de novo mais de 10 min depois do cadastro; «assinou» = o dono ativou a empresa que veio do teste (a cobrança é a P-03).
-- +goose StatementBegin
CREATE FUNCTION app_console_funil(p_desde timestamptz) RETURNS TABLE (ordem integer, etapa text, empresas integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  WITH c AS (
    SELECT t.id,
      true AS e1,
      EXISTS (SELECT 1 FROM users u WHERE u.tenant_id = t.id AND u.email_confirmado) AS e2,
      EXISTS (SELECT 1 FROM users u WHERE u.tenant_id = t.id AND u.ultimo_login > t.created_at + interval '10 minutes') AS e3,
      EXISTS (SELECT 1 FROM itens i WHERE i.tenant_id = t.id AND i.tipo = 'produto') AS e4,
      EXISTS (SELECT 1 FROM pedidos p WHERE p.tenant_id = t.id AND p.etapa = 'venda' AND p.deleted_at IS NULL) AS e5,
      (EXISTS (SELECT 1 FROM notas_fiscais n WHERE n.tenant_id = t.id AND n.status = 'autorizada' AND NOT n.simulado AND n.deleted_at IS NULL)
       OR EXISTS (SELECT 1 FROM notas_servico s WHERE s.tenant_id = t.id AND s.status = 'autorizada' AND NOT s.simulada AND s.deleted_at IS NULL)) AS e6,
      (t.situacao = 'ativa' AND t.teste_ate IS NOT NULL) AS e7
    FROM tenants t WHERE t.created_at >= p_desde
  ), d AS (
    SELECT id, e1, e1 AND e2 AS e2, e1 AND e2 AND e3 AS e3, e1 AND e2 AND e3 AND e4 AS e4,
           e1 AND e2 AND e3 AND e4 AND e5 AS e5, e1 AND e2 AND e3 AND e4 AND e5 AND e6 AS e6,
           e1 AND e2 AND e3 AND e4 AND e5 AND e6 AND e7 AS e7 FROM c
  )
  SELECT 1, 'Criou a conta', count(*) FILTER (WHERE e1)::integer FROM d UNION ALL
  SELECT 2, 'Confirmou o e-mail', count(*) FILTER (WHERE e2)::integer FROM d UNION ALL
  SELECT 3, 'Voltou ao sistema', count(*) FILTER (WHERE e3)::integer FROM d UNION ALL
  SELECT 4, 'Cadastrou um produto', count(*) FILTER (WHERE e4)::integer FROM d UNION ALL
  SELECT 5, 'Fez a primeira venda', count(*) FILTER (WHERE e5)::integer FROM d UNION ALL
  SELECT 6, 'Emitiu a primeira nota', count(*) FILTER (WHERE e6)::integer FROM d UNION ALL
  SELECT 7, 'Assinou', count(*) FILTER (WHERE e7)::integer FROM d
  ORDER BY 1
$$;
-- +goose StatementEnd

-- CD-09: uso por tela. A «atividade» é o que o histórico de alterações (audit_log) registra: só a entidade e contagens, nunca o conteúdo.
-- +goose StatementBegin
CREATE FUNCTION app_console_uso_modulos(p_dias integer) RETURNS TABLE (entidade text, eventos bigint, empresas integer, usuarios integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT a.entidade, count(*), count(DISTINCT a.tenant_id)::integer, count(DISTINCT a.ator_id)::integer
  FROM audit_log a WHERE a.created_at >= now() - make_interval(days => greatest(1, least(p_dias, 90))) GROUP BY a.entidade
$$;
-- +goose StatementEnd

-- Usuários e empresas ativos por dia (dia de São Paulo) nos últimos p_dias.
-- +goose StatementBegin
CREATE FUNCTION app_console_uso_dias(p_dias integer) RETURNS TABLE (dia date, usuarios integer, empresas integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT (a.created_at AT TIME ZONE 'America/Sao_Paulo')::date, count(DISTINCT a.ator_id)::integer, count(DISTINCT a.tenant_id)::integer
  FROM audit_log a WHERE a.ator_tipo = 'usuario' AND a.created_at >= now() - make_interval(days => greatest(1, least(p_dias, 90)))
  GROUP BY 1
$$;
-- +goose StatementEnd

-- Usuários e empresas ativos na janela (DAU, WAU, MAU numa chamada só).
-- +goose StatementBegin
CREATE FUNCTION app_console_uso_resumo() RETURNS TABLE (usuarios_hoje integer, usuarios_7 integer, usuarios_30 integer, empresas_7 integer, empresas_30 integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT count(DISTINCT a.ator_id) FILTER (WHERE (a.created_at AT TIME ZONE 'America/Sao_Paulo')::date = (now() AT TIME ZONE 'America/Sao_Paulo')::date)::integer,
         count(DISTINCT a.ator_id) FILTER (WHERE a.created_at >= now() - interval '7 days')::integer,
         count(DISTINCT a.ator_id)::integer,
         count(DISTINCT a.tenant_id) FILTER (WHERE a.created_at >= now() - interval '7 days')::integer,
         count(DISTINCT a.tenant_id)::integer
  FROM audit_log a WHERE a.ator_tipo = 'usuario' AND a.created_at >= now() - interval '30 days'
$$;
-- +goose StatementEnd

-- Atividade de cada empresa: a janela atual (p_dias) contra a anterior de mesmo tamanho.
-- +goose StatementBegin
CREATE FUNCTION app_console_uso_empresas(p_dias integer) RETURNS TABLE (empresa_id uuid, atual bigint, anterior bigint, usuarios_atual integer, ultima_em timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  WITH j AS (SELECT make_interval(days => greatest(1, least(p_dias, 45))) AS d)
  SELECT a.tenant_id,
         count(*) FILTER (WHERE a.created_at >= now() - (SELECT d FROM j)),
         count(*) FILTER (WHERE a.created_at < now() - (SELECT d FROM j)),
         count(DISTINCT a.ator_id) FILTER (WHERE a.created_at >= now() - (SELECT d FROM j))::integer,
         max(a.created_at)
  FROM audit_log a WHERE a.created_at >= now() - 2 * (SELECT d FROM j) GROUP BY a.tenant_id
$$;
-- +goose StatementEnd

-- CD-12: segurança. Só contagens; o IP, quando aparece, já está mascarado (só a rede) desde a S-09.
-- +goose StatementBegin
CREATE FUNCTION app_console_seg_resumo() RETURNS TABLE (
  forca_bruta_24h integer, tentativas_24h integer, bloqueios_24h integer, bloqueios_7d integer, varreduras_24h integer,
  falhas_2fa_24h integer, usuarios_ativos integer, usuarios_2fa integer, sessoes_ativas integer, empresas_sem_2fa integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT
    (SELECT count(*)::integer FROM seguranca_alertas WHERE tipo = 'login_forca_bruta' AND ocorrido_em >= now() - interval '24 hours'),
    (SELECT coalesce(sum(CASE WHEN detalhe->>'tentativas' ~ '^[0-9]{1,6}$' THEN (detalhe->>'tentativas')::integer ELSE 0 END), 0)::integer
       FROM seguranca_alertas WHERE tipo = 'login_forca_bruta' AND ocorrido_em >= now() - interval '24 hours'),
    (SELECT count(*)::integer FROM seguranca_alertas WHERE tipo = 'login_bloqueado' AND ocorrido_em >= now() - interval '24 hours'),
    (SELECT count(*)::integer FROM seguranca_alertas WHERE tipo = 'login_bloqueado' AND ocorrido_em >= now() - interval '7 days'),
    (SELECT count(*)::integer FROM seguranca_alertas WHERE tipo = 'varredura_rotas' AND ocorrido_em >= now() - interval '24 hours'),
    (SELECT count(*)::integer FROM usuario_2fa_falhas WHERE em >= now() - interval '24 hours'),
    (SELECT count(*)::integer FROM users WHERE ativo),
    (SELECT count(*)::integer FROM usuario_2fa f JOIN users u ON u.id = f.user_id WHERE f.ativada_em IS NOT NULL AND u.ativo),
    (SELECT count(*)::integer FROM refresh_tokens WHERE revoked_at IS NULL AND expires_at > now()),
    (SELECT count(*)::integer FROM tenants t WHERE NOT EXISTS (
        SELECT 1 FROM usuario_2fa f JOIN users u ON u.id = f.user_id WHERE u.tenant_id = t.id AND f.ativada_em IS NOT NULL AND u.ativo))
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_console_seg_dias(p_dias integer) RETURNS TABLE (dia date, forca_bruta integer, bloqueios integer, varreduras integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT (ocorrido_em AT TIME ZONE 'America/Sao_Paulo')::date,
         count(*) FILTER (WHERE tipo = 'login_forca_bruta')::integer, count(*) FILTER (WHERE tipo = 'login_bloqueado')::integer,
         count(*) FILTER (WHERE tipo = 'varredura_rotas')::integer
  FROM seguranca_alertas WHERE tipo IN ('login_forca_bruta', 'login_bloqueado', 'varredura_rotas') AND ocorrido_em >= now() - make_interval(days => greatest(1, least(p_dias, 30)))
  GROUP BY 1
$$;
-- +goose StatementEnd

-- Redes (já mascaradas) com mais alertas de ataque nos últimos 7 dias.
-- +goose StatementBegin
CREATE FUNCTION app_console_seg_redes(p_limite integer) RETURNS TABLE (rede text, alertas integer, empresas integer, ultima_em timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT ip_mascarado, count(*)::integer, count(DISTINCT tenant_id)::integer, max(ocorrido_em)
  FROM seguranca_alertas WHERE ip_mascarado <> '' AND tipo IN ('login_forca_bruta', 'login_bloqueado', 'varredura_rotas') AND ocorrido_em >= now() - interval '7 days'
  GROUP BY ip_mascarado ORDER BY 2 DESC, 4 DESC LIMIT greatest(1, least(p_limite, 20))
$$;
-- +goose StatementEnd

-- Por empresa: alertas de ataque (7 dias), usuários, usuários com 2º fator e sessões abertas.
-- +goose StatementBegin
CREATE FUNCTION app_console_seg_empresas() RETURNS TABLE (empresa_id uuid, alertas_7d integer, usuarios integer, usuarios_2fa integer, sessoes integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.id,
    (SELECT count(*)::integer FROM seguranca_alertas a WHERE a.tenant_id = t.id AND a.tipo IN ('login_forca_bruta', 'login_bloqueado', 'varredura_rotas') AND a.ocorrido_em >= now() - interval '7 days'),
    (SELECT count(*)::integer FROM users u WHERE u.tenant_id = t.id AND u.ativo),
    (SELECT count(*)::integer FROM usuario_2fa f JOIN users u ON u.id = f.user_id WHERE u.tenant_id = t.id AND u.ativo AND f.ativada_em IS NOT NULL),
    (SELECT count(*)::integer FROM refresh_tokens r WHERE r.tenant_id = t.id AND r.revoked_at IS NULL AND r.expires_at > now())
  FROM tenants t
$$;
-- +goose StatementEnd

-- CD-13: integrações por empresa. Nunca devolve token, segredo, URL nem texto de erro: só tipo, estado, datas e o número de falhas (do Mercado Pago, só estado, vencimento do token, última sincronização e a contagem de eventos que falharam; nunca erro_msg, erro_codigo nem credencial). O nome do webhook é texto livre da empresa: sai um rótulo fixo.
-- +goose StatementBegin
CREATE FUNCTION app_console_integracoes() RETURNS TABLE (empresa_id uuid, tipo text, nome text, estado text, expira_em timestamptz, ultima_sync_em timestamptz, falhas integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT c.tenant_id, 'canal', c.canal,
         CASE c.situacao WHEN 'conectada' THEN CASE WHEN c.erro_codigo <> '' THEN 'falhando' ELSE 'conectada' END WHEN 'reconectar' THEN 'reconectar' ELSE 'desconectada' END,
         k.refresh_expira_em, c.ultima_sync_em,
         (SELECT count(*)::integer FROM mkt_log l WHERE l.conta_id = c.id AND l.nivel = 'erro' AND l.em >= now() - interval '24 hours')
  FROM mkt_contas c LEFT JOIN mkt_credenciais k ON k.conta_id = c.id WHERE c.situacao <> 'desconectada'
  UNION ALL
  SELECT b.tenant_id, 'banco', b.banco,
         CASE WHEN NOT b.ativo THEN 'desativada' WHEN b.teste_ok IS FALSE OR b.webhook_erro <> '' OR b.extrato_erro <> '' THEN 'falhando' ELSE 'conectada' END,
         b.cert_validade, greatest(b.extrato_sync_em, b.cobranca_sync_em),
         (CASE WHEN b.teste_ok IS FALSE THEN 1 ELSE 0 END) + (CASE WHEN b.webhook_erro <> '' THEN 1 ELSE 0 END) + (CASE WHEN b.extrato_erro <> '' THEN 1 ELSE 0 END)
  FROM banco_api_conexoes b
  UNION ALL
  SELECT w.tenant_id, 'webhook', 'Webhook de saída',
         CASE WHEN w.desligado_auto_em IS NOT NULL THEN 'desligado' WHEN NOT w.ativo THEN 'pausado' WHEN w.falhas_seguidas > 0 THEN 'falhando' ELSE 'conectada' END,
         NULL::timestamptz, w.ultima_entrega_em, w.falhas_seguidas
  FROM webhooks w
  UNION ALL
  SELECT m.tenant_id, 'pagamento', 'mercadopago',
         CASE m.estado WHEN 'conectada' THEN 'conectada' WHEN 'reconectar' THEN 'reconectar' WHEN 'erro' THEN 'falhando' ELSE 'desativada' END,
         (SELECT min(k.expira_em) FROM integracoes_credenciais k WHERE k.conexao_id = m.id AND k.expira_em IS NOT NULL), m.ultima_sync_em,
         (SELECT count(*)::integer FROM integracoes_eventos e WHERE e.conexao_id = m.id AND e.resultado = 'falhou' AND e.em >= now() - interval '24 hours')
  FROM integracoes_conexoes m WHERE m.provedor = 'mp' AND m.estado <> 'desconectada'
$$;
-- +goose StatementEnd

-- CD-11: o que cada empresa consumiu no período (mensagens (WhatsApp) enviadas e custo de IA liquidado), em contagens e micro-dólares.
-- +goose StatementBegin
CREATE FUNCTION app_console_consumo_empresas(p_desde timestamptz) RETURNS TABLE (empresa_id uuid, ia_microusd bigint, mensagens integer, pedidos integer, notas integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.id,
    (SELECT coalesce(sum(g.custo_microusd), 0)::bigint FROM ia_gastos g WHERE g.tenant_id = t.id AND g.estado = 'liquidado' AND g.created_at >= p_desde),
    (SELECT count(*)::integer FROM msg_outbox m WHERE m.tenant_id = t.id AND m.estado IN ('enviada', 'entregue', 'lida') AND m.atualizado_em >= p_desde),
    (SELECT count(*)::integer FROM pedidos p WHERE p.tenant_id = t.id AND p.etapa = 'venda' AND p.deleted_at IS NULL AND p.created_at >= p_desde),
    (SELECT count(*)::integer FROM notas_fiscais n WHERE n.tenant_id = t.id AND n.status = 'autorizada' AND n.deleted_at IS NULL AND n.created_at >= p_desde)
  FROM tenants t
$$;
-- +goose StatementEnd

-- CD-14: fila de suporte. Lê e responde os chamados de todas as empresas; é o que a própria empresa escreveu.
-- +goose StatementBegin
CREATE FUNCTION app_console_suporte_listar(p_estado text, p_limite integer) RETURNS TABLE (
  id uuid, numero bigint, empresa_id uuid, assunto text, estado text, autor_nome text, created_at timestamptz, atualizado_em timestamptz, mensagens integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT c.id, c.numero, c.tenant_id, c.assunto, c.estado, c.autor_nome, c.created_at, c.atualizado_em,
         (SELECT count(*)::integer FROM suporte_mensagens m WHERE m.chamado_id = c.id)
  FROM suporte_chamados c WHERE p_estado = '' OR c.estado = p_estado
  ORDER BY (c.estado = 'resolvido'), c.atualizado_em DESC LIMIT greatest(1, least(p_limite, 200))
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_console_suporte_chamado(p_id uuid) RETURNS TABLE (
  id uuid, numero bigint, empresa_id uuid, assunto text, estado text, autor_nome text, autor_email text, created_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT c.id, c.numero, c.tenant_id, c.assunto, c.estado, c.autor_nome, c.autor_email, c.created_at FROM suporte_chamados c WHERE c.id = p_id
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_console_suporte_mensagens(p_id uuid) RETURNS TABLE (id uuid, autor text, autor_nome text, texto text, created_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT m.id, m.autor, m.autor_nome, m.texto, m.created_at FROM suporte_mensagens m WHERE m.chamado_id = p_id ORDER BY m.created_at, m.id
$$;
-- +goose StatementEnd

-- Grava a resposta da plataforma, marca o chamado como respondido e devolve o e-mail de quem reportou (o service avisa por e-mail).
-- +goose StatementBegin
CREATE FUNCTION app_console_suporte_responder(p_id uuid, p_msg uuid, p_texto text, p_autor text) RETURNS TABLE (empresa_id uuid, autor_email text, autor_nome text, assunto text, numero bigint)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE c suporte_chamados%ROWTYPE;
BEGIN
  SELECT * INTO c FROM suporte_chamados WHERE id = p_id FOR UPDATE;
  IF NOT FOUND THEN RETURN; END IF;
  INSERT INTO suporte_mensagens (id, tenant_id, chamado_id, autor, autor_nome, texto) VALUES (p_msg, c.tenant_id, c.id, 'plataforma', p_autor, p_texto);
  UPDATE suporte_chamados SET estado = 'respondido', atualizado_em = now(), resolvido_em = NULL WHERE id = c.id;
  RETURN QUERY SELECT c.tenant_id, c.autor_email, c.autor_nome, c.assunto, c.numero;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_console_suporte_resolver(p_id uuid, p_resolvido boolean) RETURNS TABLE (empresa_id uuid, assunto text, numero bigint)
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  UPDATE suporte_chamados SET estado = CASE WHEN p_resolvido THEN 'resolvido' ELSE 'aberto' END, atualizado_em = now(),
         resolvido_em = CASE WHEN p_resolvido THEN now() ELSE NULL END
  WHERE id = p_id RETURNING tenant_id, assunto, numero
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION
  app_console_funil(timestamptz), app_console_uso_modulos(integer), app_console_uso_dias(integer), app_console_uso_resumo(), app_console_uso_empresas(integer),
  app_console_seg_resumo(), app_console_seg_dias(integer), app_console_seg_redes(integer), app_console_seg_empresas(), app_console_integracoes(),
  app_console_consumo_empresas(timestamptz), app_console_suporte_listar(text, integer), app_console_suporte_chamado(uuid), app_console_suporte_mensagens(uuid),
  app_console_suporte_responder(uuid, uuid, text, text), app_console_suporte_resolver(uuid, boolean)
FROM PUBLIC;
GRANT EXECUTE ON FUNCTION
  app_console_funil(timestamptz), app_console_uso_modulos(integer), app_console_uso_dias(integer), app_console_uso_resumo(), app_console_uso_empresas(integer),
  app_console_seg_resumo(), app_console_seg_dias(integer), app_console_seg_redes(integer), app_console_seg_empresas(), app_console_integracoes(),
  app_console_consumo_empresas(timestamptz), app_console_suporte_listar(text, integer), app_console_suporte_chamado(uuid), app_console_suporte_mensagens(uuid),
  app_console_suporte_responder(uuid, uuid, text, text), app_console_suporte_resolver(uuid, boolean)
TO nitrous_sys;

-- ---------- CD-11: custos editáveis (configuração, não cobrança ao vivo) ----------
-- Valores em reais por mês; zero = «não informado». O dono edita pelo console (com motivo, na auditoria).
INSERT INTO plataforma_config (chave, valor) VALUES ('custos', '{"fixos":[{"chave":"vps","nome":"VPS","brl":0},{"chave":"dominio","nome":"Domínio","brl":0},{"chave":"cloudflare","nome":"Cloudflare e R2","brl":0},{"chave":"brevo","nome":"Brevo (e-mails)","brl":0},{"chave":"monitoramento","nome":"Sentry e Grafana","brl":0}],"usd_brl":5.5,"gb_brl":0,"mensagem_brl":0,"planos_brl":{"essencial":0,"pro":0,"plus":0}}')
ON CONFLICT (chave) DO NOTHING;

-- +goose Down
DROP FUNCTION app_console_suporte_resolver(uuid, boolean), app_console_suporte_responder(uuid, uuid, text, text), app_console_suporte_mensagens(uuid),
  app_console_suporte_chamado(uuid), app_console_suporte_listar(text, integer), app_console_consumo_empresas(timestamptz), app_console_integracoes(),
  app_console_seg_empresas(), app_console_seg_redes(integer), app_console_seg_dias(integer), app_console_seg_resumo(), app_console_uso_empresas(integer),
  app_console_uso_resumo(), app_console_uso_dias(integer), app_console_uso_modulos(integer), app_console_funil(timestamptz), app_avisos_plataforma();
DROP TABLE plataforma_notas, plataforma_avisos, suporte_mensagens, suporte_chamados;
DELETE FROM plataforma_config WHERE chave = 'custos';
