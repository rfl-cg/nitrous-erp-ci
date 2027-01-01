-- CD-36: tela «WhatsApp» do console do dono. Só contagens e estado por canal de empresa: nada de telefone, nome de
-- instância, contato ou texto. As funções leem msg_canais, msg_outbox e plataforma_whatsapp_estado entre empresas
-- (SECURITY DEFINER) e só o nitrous_sys executa.
-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_console_whatsapp_numeros(p_hoje timestamptz)
RETURNS TABLE (tenant_id uuid, ativo boolean, situacao text, desde timestamptz, enviadas bigint, falhas bigint, fila bigint)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  WITH contagem AS (
    SELECT o.canal_id,
      count(*) FILTER (WHERE o.enviado_em >= p_hoje) AS enviadas,
      count(*) FILTER (WHERE o.estado IN ('morta', 'bloqueada') AND o.atualizado_em >= p_hoje) AS falhas,
      count(*) FILTER (WHERE o.estado IN ('pendente', 'em_andamento')) AS fila
    FROM msg_outbox o
    WHERE o.canal_tipo = 'whatsapp'
      AND (o.enviado_em >= p_hoje OR o.estado IN ('pendente', 'em_andamento') OR (o.estado IN ('morta', 'bloqueada') AND o.atualizado_em >= p_hoje))
    GROUP BY o.canal_id
  ), canal AS (
    SELECT c.id, c.tenant_id, c.ativo, c.desconectado_em, e.estado, e.desde,
      -- a conferência do canal é mais nova que o último aviso do provedor
      c.desconectado_em IS NOT NULL AND (e.atualizado_em IS NULL OR c.desconectado_em > e.atualizado_em) AS caiu
    FROM msg_canais c
    LEFT JOIN plataforma_whatsapp_estado e ON e.instancia = c.instancia AND NOT e.da_plataforma
    WHERE c.tipo = 'whatsapp'
  )
  SELECT k.tenant_id, k.ativo,
    CASE WHEN k.caiu THEN 'desconectado'
         WHEN k.estado = 'open' THEN 'conectado'
         WHEN k.estado IN ('close', 'connecting') THEN 'desconectado'
         ELSE 'sem_informacao' END,
    CASE WHEN k.caiu THEN k.desconectado_em
         WHEN k.estado IN ('open', 'close', 'connecting') THEN k.desde END,
    coalesce(n.enviadas, 0), coalesce(n.falhas, 0), coalesce(n.fila, 0)
  FROM canal k
  LEFT JOIN contagem n ON n.canal_id = k.id
$$;
-- +goose StatementEnd
-- +goose StatementBegin
-- Envios por dia de Brasília: as enviadas contam no dia do envio; as falhas (a fila desistiu ou encerrou sem enviar), no dia disso.
CREATE FUNCTION app_console_whatsapp_envios(p_desde timestamptz)
RETURNS TABLE (dia date, entregues bigint, sem_confirmacao bigint, falhas bigint)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT (CASE WHEN estado IN ('morta', 'bloqueada') THEN atualizado_em ELSE enviado_em END AT TIME ZONE 'America/Sao_Paulo')::date,
    count(*) FILTER (WHERE estado IN ('entregue', 'lida')),
    count(*) FILTER (WHERE estado = 'enviada'),
    count(*) FILTER (WHERE estado IN ('morta', 'bloqueada'))
  FROM msg_outbox
  WHERE canal_tipo = 'whatsapp'
    AND ((estado IN ('enviada', 'entregue', 'lida') AND enviado_em >= p_desde) OR (estado IN ('morta', 'bloqueada') AND atualizado_em >= p_desde))
  GROUP BY 1
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_console_whatsapp_numeros(timestamptz), app_console_whatsapp_envios(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_whatsapp_numeros(timestamptz), app_console_whatsapp_envios(timestamptz) TO nitrous_sys;

-- A rodada de envio (nitrous_sys) precisa saber o canal e o prazo para não reservar o que está em pausa.
GRANT SELECT (canal_tipo, expira_em) ON msg_outbox TO nitrous_sys;

-- +goose Down
REVOKE SELECT (canal_tipo, expira_em) ON msg_outbox FROM nitrous_sys;
DROP FUNCTION app_console_whatsapp_numeros(timestamptz), app_console_whatsapp_envios(timestamptz);
