-- CD-15, CD-16, CD-18 e CD-20: console do dono, fase 3 (operação). Docs: docs/modulos/console-dono.md §3 «F3».
-- Mesma regra da 0370: o nitrous_sys NÃO ganha nenhum GRANT novo em tabela de empresa. Toda leitura entre empresas passa por função
-- SECURITY DEFINER com colunas fixas (só contagens, estados e datas: nunca o texto da mensagem, o destino, o corpo do webhook ou o erro),
-- e a única escrita em tabela de empresa é o «reprocessar», que só devolve registros com erro à fila. O nitrous_app não executa nenhuma
-- função app_console_*. Fica de fora (por decisão, ver docs): CD-17 (entrar como suporte), CD-19 (página pública) e CD-21 (planos).
-- +goose Up

-- ---------- CD-16: liberação de recursos por empresa ----------
-- Tabela da PLATAFORMA (sem tenant_id, de propósito, como plataforma_avisos): só o nitrous_sys acessa. A empresa descobre o que está
-- ligado para ela por app_recursos_plataforma(), que usa a empresa da própria sessão (não aceita parâmetro).
CREATE TABLE plataforma_recursos (
  chave          text PRIMARY KEY CHECK (chave ~ '^[a-z0-9-]{3,40}$'),
  nome           text NOT NULL CHECK (length(nome) BETWEEN 3 AND 80),
  descricao      text NOT NULL DEFAULT '' CHECK (length(descricao) <= 300),
  estado         text NOT NULL DEFAULT 'desligado' CHECK (estado IN ('desligado', 'algumas', 'todas')),
  empresas       uuid[] NOT NULL DEFAULT '{}', -- sem FK de propósito: a lista é do dono, não pertence a nenhuma empresa
  criado_em      timestamptz NOT NULL DEFAULT now(),
  atualizado_em  timestamptz NOT NULL DEFAULT now(),
  atualizado_por text NOT NULL DEFAULT ''
);

-- ---------- CD-18: alertas enviados ao dono (deduplicação e histórico) ----------
CREATE TABLE plataforma_alertas (
  chave          text PRIMARY KEY,
  nivel          text NOT NULL CHECK (nivel IN ('critico', 'atencao', 'info')),
  area           text NOT NULL,
  titulo         text NOT NULL,
  primeiro_em    timestamptz NOT NULL DEFAULT now(),
  ultimo_envio   timestamptz NOT NULL DEFAULT now(),
  envios         integer NOT NULL DEFAULT 1,
  resolvido_em   timestamptz
);
CREATE INDEX plataforma_alertas_recentes ON plataforma_alertas (ultimo_envio DESC);

-- ---------- CD-20: pedidos de LGPD das empresas ----------
-- O dono registra o pedido recebido (exportação ou exclusão de dados) e acompanha o prazo. Nada é apagado nem exportado por aqui:
-- apagar dado é irreversível e continua dependendo de decisão do Rafael (AGENTS.md, regra 9).
CREATE TABLE plataforma_lgpd_pedidos (
  id             uuid PRIMARY KEY,
  empresa_id     uuid NOT NULL, -- sem FK: o pedido sobrevive à empresa
  empresa_nome   text NOT NULL,
  tipo           text NOT NULL CHECK (tipo IN ('exportacao', 'exclusao')),
  solicitante    text NOT NULL CHECK (length(solicitante) BETWEEN 3 AND 120), -- quem pediu (nome ou função; sem CPF)
  estado         text NOT NULL DEFAULT 'aberto' CHECK (estado IN ('aberto', 'em_andamento', 'concluido', 'recusado')),
  prazo_em       timestamptz NOT NULL,
  resposta       text NOT NULL DEFAULT '' CHECK (length(resposta) <= 600),
  criado_por     text NOT NULL,
  criado_em      timestamptz NOT NULL DEFAULT now(),
  atualizado_em  timestamptz NOT NULL DEFAULT now(),
  concluido_em   timestamptz
);
CREATE INDEX plataforma_lgpd_estado ON plataforma_lgpd_pedidos (estado, prazo_em);
CREATE INDEX plataforma_lgpd_empresa ON plataforma_lgpd_pedidos (empresa_id, criado_em DESC);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_recursos', 'plataforma_alertas', 'plataforma_lgpd_pedidos'] LOOP
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE ON plataforma_recursos, plataforma_alertas, plataforma_lgpd_pedidos TO nitrous_sys;

-- Recursos ligados para a empresa da sessão (app.tenant_id). Sem tenant na sessão, não devolve nada.
-- +goose StatementBegin
CREATE FUNCTION app_recursos_plataforma() RETURNS TABLE (chave text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT r.chave FROM plataforma_recursos r
  WHERE app_tenant() IS NOT NULL AND (r.estado = 'todas' OR (r.estado = 'algumas' AND app_tenant() = ANY (r.empresas)))
  ORDER BY r.chave
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_recursos_plataforma() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_recursos_plataforma() TO nitrous_app;

-- ---------- CD-15: filas e tarefas ----------
-- Contagens por fila: pendentes (esperando ou em andamento), com erro (parados até alguém agir) e as datas. Nada do conteúdo.
-- +goose StatementBegin
CREATE FUNCTION app_console_filas() RETURNS TABLE (fila text, pendentes integer, com_erro integer, mais_antigo timestamptz, ultima_execucao timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT 'mensagens', count(*) FILTER (WHERE estado IN ('pendente', 'em_andamento'))::integer, count(*) FILTER (WHERE estado = 'morta')::integer,
         min(criado_em) FILTER (WHERE estado IN ('pendente', 'em_andamento')), max(enviado_em) FROM msg_outbox
  UNION ALL
  SELECT 'webhooks', count(*) FILTER (WHERE estado = 'pendente')::integer, count(*) FILTER (WHERE estado = 'falhou' AND NOT teste)::integer,
         min(criado_em) FILTER (WHERE estado = 'pendente'), max(ultima_tentativa_em) FROM webhook_entregas
  UNION ALL
  SELECT 'eventos', count(*) FILTER (WHERE estado IN ('pendente', 'em_andamento'))::integer, count(*) FILTER (WHERE estado = 'falhou')::integer,
         min(proxima_em) FILTER (WHERE estado IN ('pendente', 'em_andamento')), max(entregue_em) FROM evento_entregas
  UNION ALL
  SELECT 'sincronizacao', count(*) FILTER (WHERE estado IN ('pendente', 'reservado'))::integer, count(*) FILTER (WHERE estado = 'falhou')::integer,
         min(criado_em) FILTER (WHERE estado IN ('pendente', 'reservado')), max(concluido_em) FROM mkt_jobs
  UNION ALL
  SELECT 'avisos-canais', count(*) FILTER (WHERE estado IN ('pendente', 'reservado'))::integer, count(*) FILTER (WHERE estado = 'falhou')::integer,
         min(recebido_em) FILTER (WHERE estado IN ('pendente', 'reservado')), max(processado_em) FROM mkt_avisos
  UNION ALL
  SELECT 'email-marketing', count(*) FILTER (WHERE situacao IN ('fila', 'processando'))::integer, count(*) FILTER (WHERE situacao = 'erro')::integer,
         min(tentar_em) FILTER (WHERE situacao IN ('fila', 'processando')), max(enviado_em) FROM mk_envios
  UNION ALL
  SELECT 'notas-lote', count(*) FILTER (WHERE status IN ('pendente', 'processando'))::integer, count(*) FILTER (WHERE status = 'rejeitada')::integer,
         min(updated_at) FILTER (WHERE status IN ('pendente', 'processando')), max(updated_at) FILTER (WHERE status IN ('autorizada', 'gerada')) FROM notas_lote_itens
$$;
-- +goose StatementEnd

-- Quais empresas têm fila parada ou com erro (só contagens por empresa).
-- +goose StatementBegin
CREATE FUNCTION app_console_filas_empresas() RETURNS TABLE (fila text, empresa_id uuid, pendentes integer, com_erro integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT x.fila, x.tenant_id, x.pendentes, x.com_erro FROM (
    SELECT 'mensagens'::text AS fila, tenant_id, count(*) FILTER (WHERE estado IN ('pendente', 'em_andamento'))::integer AS pendentes, count(*) FILTER (WHERE estado = 'morta')::integer AS com_erro FROM msg_outbox GROUP BY tenant_id
    UNION ALL
    SELECT 'webhooks', tenant_id, count(*) FILTER (WHERE estado = 'pendente')::integer, count(*) FILTER (WHERE estado = 'falhou' AND NOT teste)::integer FROM webhook_entregas GROUP BY tenant_id
    UNION ALL
    SELECT 'eventos', tenant_id, count(*) FILTER (WHERE estado IN ('pendente', 'em_andamento'))::integer, count(*) FILTER (WHERE estado = 'falhou')::integer FROM evento_entregas GROUP BY tenant_id
    UNION ALL
    SELECT 'sincronizacao', tenant_id, count(*) FILTER (WHERE estado IN ('pendente', 'reservado'))::integer, count(*) FILTER (WHERE estado = 'falhou')::integer FROM mkt_jobs GROUP BY tenant_id
    UNION ALL
    SELECT 'avisos-canais', tenant_id, count(*) FILTER (WHERE estado IN ('pendente', 'reservado'))::integer, count(*) FILTER (WHERE estado = 'falhou')::integer FROM mkt_avisos GROUP BY tenant_id
    UNION ALL
    SELECT 'email-marketing', tenant_id, count(*) FILTER (WHERE situacao IN ('fila', 'processando'))::integer, count(*) FILTER (WHERE situacao = 'erro')::integer FROM mk_envios GROUP BY tenant_id
    UNION ALL
    SELECT 'notas-lote', tenant_id, count(*) FILTER (WHERE status IN ('pendente', 'processando'))::integer, count(*) FILTER (WHERE status = 'rejeitada')::integer FROM notas_lote_itens GROUP BY tenant_id
  ) x WHERE x.pendentes > 0 OR x.com_erro > 0
$$;
-- +goose StatementEnd

-- Devolve à fila os registros com erro (no máximo p_limite por chamada; p_empresa nulo = todas as empresas). Só as filas em que repetir é
-- seguro: mensagem só se nenhuma tentativa chegou a chamar o provedor (pode_ter_enviado = false, marca que nunca volta atrás) e só
-- se foi criada nas últimas 24 h; o resto fica de fora e conta como «ignorados», para não mandar duas vezes ao cliente nem um aviso velho.
ALTER TABLE msg_outbox ADD COLUMN pode_ter_enviado boolean NOT NULL DEFAULT false;
UPDATE msg_outbox SET pode_ter_enviado = true WHERE estado = 'morta'; -- o que já morreu antes desta coluna não tem como provar o contrário

-- +goose StatementBegin
CREATE FUNCTION app_console_reprocessar(p_fila text, p_empresa uuid, p_limite integer) RETURNS TABLE (reprocessados integer, ignorados integer)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  lim integer := greatest(1, least(coalesce(p_limite, 200), 500));
  n integer := 0;
  ign integer := 0;
BEGIN
  IF p_fila = 'mensagens' THEN
    SELECT count(*)::integer INTO ign FROM msg_outbox WHERE estado = 'morta' AND (pode_ter_enviado OR enviando_desde IS NOT NULL OR criado_em < now() - interval '24 hours') AND (p_empresa IS NULL OR tenant_id = p_empresa);
    WITH alvo AS (
      SELECT id FROM msg_outbox WHERE estado = 'morta' AND NOT pode_ter_enviado AND enviando_desde IS NULL AND criado_em >= now() - interval '24 hours' AND (p_empresa IS NULL OR tenant_id = p_empresa) ORDER BY criado_em LIMIT lim FOR UPDATE SKIP LOCKED
    ), up AS (
      UPDATE msg_outbox m SET estado = 'pendente', tentativas = 0, erro = '', proxima_em = now(), reservado_ate = NULL, atualizado_em = now()
      FROM alvo WHERE m.id = alvo.id RETURNING 1
    ) SELECT count(*)::integer INTO n FROM up;
  ELSIF p_fila = 'webhooks' THEN
    WITH alvo AS (
      SELECT id FROM webhook_entregas WHERE estado = 'falhou' AND NOT teste AND (p_empresa IS NULL OR tenant_id = p_empresa) ORDER BY criado_em LIMIT lim FOR UPDATE SKIP LOCKED
    ), up AS (
      UPDATE webhook_entregas w SET estado = 'pendente', tentativas = 0, proxima_em = now(), erro = NULL
      FROM alvo WHERE w.id = alvo.id RETURNING 1
    ) SELECT count(*)::integer INTO n FROM up;
  ELSIF p_fila = 'eventos' THEN
    WITH alvo AS (
      SELECT evento_id, consumidor FROM evento_entregas WHERE estado = 'falhou' AND (p_empresa IS NULL OR tenant_id = p_empresa) ORDER BY seq LIMIT lim FOR UPDATE SKIP LOCKED
    ), up AS (
      UPDATE evento_entregas e SET estado = 'pendente', tentativas = 0, proxima_em = now(), reservado_ate = NULL, ultimo_erro = NULL
      FROM alvo WHERE e.evento_id = alvo.evento_id AND e.consumidor = alvo.consumidor RETURNING 1
    ) SELECT count(*)::integer INTO n FROM up;
  ELSIF p_fila = 'sincronizacao' THEN
    -- o índice único só deixa um job pendente por (conta, chave): o que já tem um igual esperando fica de fora
    WITH alvo AS (
      SELECT j.id FROM mkt_jobs j WHERE j.estado = 'falhou' AND (p_empresa IS NULL OR j.tenant_id = p_empresa)
        AND NOT EXISTS (SELECT 1 FROM mkt_jobs p WHERE p.conta_id = j.conta_id AND p.chave_idempotencia = j.chave_idempotencia AND p.estado = 'pendente')
      ORDER BY j.criado_em LIMIT lim FOR UPDATE SKIP LOCKED
    ), up AS (
      UPDATE mkt_jobs j SET estado = 'pendente', tentativas = 0, proxima_em = now(), reservado_ate = NULL, erro_publico = '', erro_tecnico = '', concluido_em = NULL
      FROM alvo WHERE j.id = alvo.id RETURNING 1
    ) SELECT count(*)::integer INTO n FROM up;
  ELSE
    RAISE EXCEPTION 'fila_invalida' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY SELECT n, ign;
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_console_filas(), app_console_filas_empresas(), app_console_reprocessar(text, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_filas(), app_console_filas_empresas(), app_console_reprocessar(text, uuid, integer) TO nitrous_sys;

-- ---------- CD-18: configuração do resumo diário e dos alertas ----------
INSERT INTO plataforma_config (chave, valor) VALUES ('resumo', '{"ativo":false,"hora":8,"alertas":true}') ON CONFLICT (chave) DO NOTHING;

-- +goose Down
ALTER TABLE msg_outbox DROP COLUMN pode_ter_enviado;
DROP FUNCTION app_console_reprocessar(text, uuid, integer), app_console_filas_empresas(), app_console_filas(), app_recursos_plataforma();
DROP TABLE plataforma_lgpd_pedidos, plataforma_alertas, plataforma_recursos;
DELETE FROM plataforma_config WHERE chave IN ('resumo', 'resumo_ultimo');
