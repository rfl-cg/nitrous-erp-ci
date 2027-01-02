-- ALE-71B: «erros repetidos» e «erros em aumento» liam as fontes duas vezes. Só a consulta muda; os limiares e o resultado são os mesmos.
-- +goose Up
SET LOCAL lock_timeout = '10s';
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_console_alertas_padroes(p_agora timestamptz, p_limites jsonb, p_areas jsonb)
RETURNS TABLE (tipo text, empresa uuid, area text, codigo text, total bigint, base numeric)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $fn$
DECLARE
  v_fonte text;
  v_erros text := '';
  v_filtro jsonb;
BEGIN
  v_filtro := jsonb_build_object('de', p_agora - interval '25 hours', 'ate', p_agora + interval '1 second', 'gravidade', 'erro', 'areas', p_areas);
  FOREACH v_fonte IN ARRAY ARRAY['alteracoes','integracoes','banco','notas','console'] LOOP
    v_erros := v_erros || CASE WHEN v_erros = '' THEN '' ELSE ' UNION ALL ' END
      || 'SELECT quando, area, acao FROM (' || app_registros_sql(v_fonte, v_filtro) || ') t';
  END LOOP;

  -- ALE-71B: as duas condições de erro saem de uma leitura só das fontes
  RETURN QUERY EXECUTE 'WITH e AS MATERIALIZED (' || v_erros || ')
    SELECT ''erro_repetido''::text, NULL::uuid, e.area, e.acao, count(*), 0::numeric FROM e
      WHERE e.quando > $1 - make_interval(mins => $2) AND e.quando <= $1 GROUP BY e.area, e.acao HAVING count(*) >= $3
    UNION ALL
    SELECT ''erro_pico''::text, NULL::uuid, ''''::text, ''''::text,
        count(*) FILTER (WHERE e.quando > $1 - interval ''1 hour''),
        round(count(*) FILTER (WHERE e.quando <= $1 - interval ''1 hour'') / 24.0, 2)
      FROM e WHERE e.quando <= $1
      HAVING count(*) FILTER (WHERE e.quando > $1 - interval ''1 hour'') >= $4
        AND count(*) FILTER (WHERE e.quando > $1 - interval ''1 hour'') > $5 * (count(*) FILTER (WHERE e.quando <= $1 - interval ''1 hour'') / 24.0)'
    USING p_agora, (p_limites->>'erro_min')::int, (p_limites->>'erro_qtd')::bigint, (p_limites->>'pico_qtd')::bigint, (p_limites->>'pico_vezes')::numeric;

  RETURN QUERY
    SELECT 'exclusao'::text, x.tenant_id, ''::text, ''::text, max(x.n), 0::numeric FROM (
      SELECT a.tenant_id, count(*) n FROM audit_log a
      WHERE a.created_at > p_agora - make_interval(mins => (p_limites->>'exclusao_min')::int) AND a.created_at <= p_agora
        AND a.acao ~ '(^|[_:])(exclu|apag)' AND a.ator_tipo <> 'sistema' -- a limpeza programada apaga muito e não é ninguém
      GROUP BY a.tenant_id, a.ator_tipo, a.ator_id, a.ator_nome
      HAVING count(*) >= (p_limites->>'exclusao_qtd')::bigint) x
    GROUP BY x.tenant_id;

  RETURN QUERY
    SELECT 'acesso'::text, x.tenant_id, ''::text, ''::text, max(x.n), 0::numeric FROM (
      SELECT l.tenant_id, count(*) n FROM acesso_log l
      WHERE l.criado_em > p_agora - make_interval(mins => (p_limites->>'acesso_min')::int) AND l.criado_em <= p_agora
        AND l.evento = 'negado' AND coalesce(l.usuario_id, l.ator_id) IS NOT NULL
      GROUP BY l.tenant_id, coalesce(l.usuario_id, l.ator_id)
      HAVING count(*) >= (p_limites->>'acesso_qtd')::bigint) x
    GROUP BY x.tenant_id;

  -- uma passada só na janela: o último sem falha de cada conexão sai da própria leitura (índice por data)
  RETURN QUERY
    SELECT 'integracao'::text, x.tenant_id, ''::text, app_registro_codigo(x.provedor), count(*), 0::numeric
    FROM (SELECT i.tenant_id, i.conexao_id, i.provedor, i.em, i.resultado,
            max(i.em) FILTER (WHERE i.resultado <> 'falhou') OVER (PARTITION BY i.tenant_id, i.conexao_id, i.provedor) AS ultimo_ok
          FROM integracoes_eventos i
          WHERE i.em <= p_agora AND i.em > p_agora - interval '7 days') x
    WHERE x.resultado = 'falhou' AND x.em > coalesce(x.ultimo_ok, '-infinity'::timestamptz)
    GROUP BY x.tenant_id, x.conexao_id, x.provedor
    HAVING min(x.em) <= p_agora - make_interval(hours => (p_limites->>'integracao_horas')::int)
       AND max(x.em) > p_agora - make_interval(hours => (p_limites->>'integracao_horas')::int);

  -- o que já está aberto segue aberto enquanto o último evento de alguma conexão for falha, sem olhar há quanto tempo
  RETURN QUERY
    SELECT 'integracao_segue'::text, d.empresa_id, ''::text, split_part(d.chave, '|', 3), 0::bigint, 0::numeric
    FROM plataforma_deteccoes d
    WHERE d.item = 'integracao' AND d.resolvido_em IS NULL AND EXISTS (
      SELECT 1 FROM (SELECT DISTINCT ON (i.conexao_id) i.resultado FROM integracoes_eventos i
        WHERE i.tenant_id = d.empresa_id AND app_registro_codigo(i.provedor) = split_part(d.chave, '|', 3) AND i.em <= p_agora
        ORDER BY i.conexao_id, i.em DESC) u
      WHERE u.resultado = 'falhou');
END $fn$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_console_alertas_padroes(p_agora timestamptz, p_limites jsonb, p_areas jsonb)
RETURNS TABLE (tipo text, empresa uuid, area text, codigo text, total bigint, base numeric)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $fn$
DECLARE
  v_fonte text;
  v_erros text := '';
  v_filtro jsonb;
BEGIN
  v_filtro := jsonb_build_object('de', p_agora - interval '25 hours', 'ate', p_agora + interval '1 second', 'gravidade', 'erro', 'areas', p_areas);
  FOREACH v_fonte IN ARRAY ARRAY['alteracoes','integracoes','banco','notas','console'] LOOP
    v_erros := v_erros || CASE WHEN v_erros = '' THEN '' ELSE ' UNION ALL ' END
      || 'SELECT quando, area, acao FROM (' || app_registros_sql(v_fonte, v_filtro) || ') t';
  END LOOP;

  RETURN QUERY EXECUTE 'SELECT ''erro_repetido''::text, NULL::uuid, e.area, e.acao, count(*), 0::numeric FROM (' || v_erros || ') e
    WHERE e.quando > $1 - make_interval(mins => $2) AND e.quando <= $1 GROUP BY e.area, e.acao HAVING count(*) >= $3'
    USING p_agora, (p_limites->>'erro_min')::int, (p_limites->>'erro_qtd')::bigint;

  RETURN QUERY EXECUTE 'SELECT ''erro_pico''::text, NULL::uuid, ''''::text, ''''::text,
      count(*) FILTER (WHERE e.quando > $1 - interval ''1 hour''),
      round(count(*) FILTER (WHERE e.quando <= $1 - interval ''1 hour'') / 24.0, 2)
    FROM (' || v_erros || ') e WHERE e.quando <= $1
    HAVING count(*) FILTER (WHERE e.quando > $1 - interval ''1 hour'') >= $2
      AND count(*) FILTER (WHERE e.quando > $1 - interval ''1 hour'') > $3 * (count(*) FILTER (WHERE e.quando <= $1 - interval ''1 hour'') / 24.0)'
    USING p_agora, (p_limites->>'pico_qtd')::bigint, (p_limites->>'pico_vezes')::numeric;

  RETURN QUERY
    SELECT 'exclusao'::text, x.tenant_id, ''::text, ''::text, max(x.n), 0::numeric FROM (
      SELECT a.tenant_id, count(*) n FROM audit_log a
      WHERE a.created_at > p_agora - make_interval(mins => (p_limites->>'exclusao_min')::int) AND a.created_at <= p_agora
        AND a.acao ~ '(^|[_:])(exclu|apag)' AND a.ator_tipo <> 'sistema' -- a limpeza programada apaga muito e não é ninguém
      GROUP BY a.tenant_id, a.ator_tipo, a.ator_id, a.ator_nome
      HAVING count(*) >= (p_limites->>'exclusao_qtd')::bigint) x
    GROUP BY x.tenant_id;

  RETURN QUERY
    SELECT 'acesso'::text, x.tenant_id, ''::text, ''::text, max(x.n), 0::numeric FROM (
      SELECT l.tenant_id, count(*) n FROM acesso_log l
      WHERE l.criado_em > p_agora - make_interval(mins => (p_limites->>'acesso_min')::int) AND l.criado_em <= p_agora
        AND l.evento = 'negado' AND coalesce(l.usuario_id, l.ator_id) IS NOT NULL
      GROUP BY l.tenant_id, coalesce(l.usuario_id, l.ator_id)
      HAVING count(*) >= (p_limites->>'acesso_qtd')::bigint) x
    GROUP BY x.tenant_id;

  -- uma passada só na janela: o último sem falha de cada conexão sai da própria leitura (índice por data)
  RETURN QUERY
    SELECT 'integracao'::text, x.tenant_id, ''::text, app_registro_codigo(x.provedor), count(*), 0::numeric
    FROM (SELECT i.tenant_id, i.conexao_id, i.provedor, i.em, i.resultado,
            max(i.em) FILTER (WHERE i.resultado <> 'falhou') OVER (PARTITION BY i.tenant_id, i.conexao_id, i.provedor) AS ultimo_ok
          FROM integracoes_eventos i
          WHERE i.em <= p_agora AND i.em > p_agora - interval '7 days') x
    WHERE x.resultado = 'falhou' AND x.em > coalesce(x.ultimo_ok, '-infinity'::timestamptz)
    GROUP BY x.tenant_id, x.conexao_id, x.provedor
    HAVING min(x.em) <= p_agora - make_interval(hours => (p_limites->>'integracao_horas')::int)
       AND max(x.em) > p_agora - make_interval(hours => (p_limites->>'integracao_horas')::int);

  -- o que já está aberto segue aberto enquanto o último evento de alguma conexão for falha, sem olhar há quanto tempo
  RETURN QUERY
    SELECT 'integracao_segue'::text, d.empresa_id, ''::text, split_part(d.chave, '|', 3), 0::bigint, 0::numeric
    FROM plataforma_deteccoes d
    WHERE d.item = 'integracao' AND d.resolvido_em IS NULL AND EXISTS (
      SELECT 1 FROM (SELECT DISTINCT ON (i.conexao_id) i.resultado FROM integracoes_eventos i
        WHERE i.tenant_id = d.empresa_id AND app_registro_codigo(i.provedor) = split_part(d.chave, '|', 3) AND i.em <= p_agora
        ORDER BY i.conexao_id, i.em DESC) u
      WHERE u.resultado = 'falhou');
END $fn$;
-- +goose StatementEnd
