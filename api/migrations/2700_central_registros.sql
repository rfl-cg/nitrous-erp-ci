-- REG-03: consulta única dos registros. Nada é copiado: as funções leem as tabelas que já existem e devolvem só códigos, ids e
-- datas. Nenhuma delas lê dados, nome, resumo, mensagem, motivo, texto ou XML.
--  * app_registros_listar / app_registros_contar (SECURITY INVOKER): a empresa, como nitrous_app, com a RLS de sempre.
--  * app_console_registros_* (SECURITY DEFINER, só o nitrous_sys): o dono, entre empresas, como as app_console_* da 0270. O id de
--    quem agiu não sai: só o rótulo curto.
-- +goose Up

-- Um código gravado por terceiros (ação, provedor, entidade) só sai se tiver cara de código; o resto vira «outro».
-- +goose StatementBegin
CREATE FUNCTION app_registro_codigo(t text) RETURNS text LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT CASE WHEN t IS NULL THEN '' WHEN t ~ '^[A-Za-z0-9_.:-]{1,80}$' THEN t ELSE 'outro' END
$$;
-- +goose StatementEnd

-- A consulta de uma fonte, já com os filtros. Todo valor entra por %L (literal escapado): o planejador vê a constante e usa o
-- índice da data. O filtro é o jsonb montado pelo service (pacote internal/registros); nunca SQL.
-- +goose StatementBegin
CREATE FUNCTION app_registros_sql(p_fonte text, f jsonb) RETURNS text LANGUAGE plpgsql STABLE SET search_path = public, pg_temp AS $fn$
DECLARE
  base text;
  onde text := ' WHERE true';
  areas text := coalesce(f->'areas', '{}'::jsonb)::text;
BEGIN
  CASE p_fonte
  WHEN 'alteracoes' THEN
    base := format($q$SELECT 'alteracoes'::text fonte, a.id, a.created_at quando, a.tenant_id empresa, a.loja_id loja, a.ator_tipo, a.ator_id,
      app_registro_codigo(a.canal) canal, app_registro_codigo(a.entidade) objeto_tipo, a.entidade_id objeto,
      coalesce(%L::jsonb ->> a.entidade, 'outros') area,
      app_registro_codigo(a.entidade) || '.' || app_registro_codigo(a.acao) acao,
      CASE WHEN a.acao ~ '(^|_)(erro|falh)' THEN 'erro' WHEN a.acao ~ '(^|_)(recus|rejeit|bloque|negad|denegad|divergen)|sem_resposta' THEN 'aviso' ELSE 'info' END gravidade,
      CASE WHEN a.acao ~ '(^|_)(erro|falh)' THEN 'erro' WHEN a.acao ~ '(^|_)(recus|rejeit|bloque|negad|denegad)' THEN 'recusado' ELSE 'ok' END resultado,
      ''::text codigo_erro, coalesce(a.operacao_id, '') operacao, a.operacao_id operacao_chave, ''::text operacao_origem
      FROM audit_log a$q$, areas);
  WHEN 'acessos' THEN
    base := format($q$SELECT 'acessos'::text, l.id, l.criado_em, l.tenant_id, NULL::uuid, l.ator_tipo, coalesce(l.usuario_id, l.ator_id),
      app_registro_codigo(l.canal), app_registro_codigo(l.dominio), l.entidade_id,
      coalesce(%L::jsonb ->> split_part(coalesce(l.dominio, ''), '.', 1), 'seguranca'),
      'acesso.' || app_registro_codigo(l.evento),
      CASE WHEN l.evento IN ('negado', 'rejeitado', 'emergencia') THEN 'aviso' ELSE 'info' END,
      CASE WHEN l.evento IN ('negado', 'rejeitado') THEN 'recusado' ELSE 'ok' END,
      ''::text, ''::text, NULL::text, ''::text
      FROM acesso_log l$q$, areas);
  WHEN 'integracoes' THEN
    base := $q$SELECT 'integracoes'::text, e.id, e.em, e.tenant_id, NULL::uuid, 'sistema'::text, NULL::uuid,
      ''::text, app_registro_codigo(e.provedor), e.conexao_id, 'integracoes'::text,
      'integracao.' || app_registro_codigo(e.tipo),
      CASE e.resultado WHEN 'falhou' THEN 'erro' WHEN 'aviso' THEN 'aviso' ELSE 'info' END,
      CASE e.resultado WHEN 'falhou' THEN 'erro' ELSE 'ok' END,
      ''::text, ''::text, NULL::text, ''::text
      FROM integracoes_eventos e$q$;
  WHEN 'banco' THEN
    base := $q$SELECT 'banco'::text, b.id, b.created_at, b.tenant_id, NULL::uuid, 'sistema'::text, NULL::uuid,
      ''::text, 'banco_api_conexao'::text, b.conexao_id, 'financeiro'::text,
      'banco.aviso_' || app_registro_codigo(b.tipo),
      CASE WHEN b.resultado = 'erro' THEN 'erro' WHEN b.resultado IN ('nao_confirmado', 'nao_encontrado', 'conferencia') THEN 'aviso' ELSE 'info' END,
      CASE WHEN b.resultado = 'erro' THEN 'erro' WHEN b.resultado = 'nao_confirmado' THEN 'recusado' ELSE 'ok' END,
      CASE WHEN b.resultado IN ('erro', 'nao_confirmado', 'nao_encontrado', 'conferencia') THEN app_registro_codigo(b.resultado) ELSE '' END, ''::text, NULL::text, ''::text
      FROM banco_api_eventos b$q$;
  WHEN 'notas' THEN
    base := $q$SELECT 'notas'::text, n.id, n.created_at, n.tenant_id, nf.loja_id, CASE WHEN n.created_by IS NULL THEN 'sistema' ELSE 'usuario' END::text, n.created_by,
      ''::text, 'nota_fiscal'::text, n.nota_id, 'fiscal'::text,
      'nota.' || app_registro_codigo(n.tipo),
      CASE n.status WHEN 'rejeitado' THEN 'erro' WHEN 'pendente' THEN 'aviso' ELSE 'info' END,
      CASE n.status WHEN 'rejeitado' THEN 'recusado' WHEN 'pendente' THEN '' ELSE 'ok' END,
      CASE WHEN n.status = 'rejeitado' THEN coalesce(n.cstat::text, '') ELSE '' END, ''::text, NULL::text, ''::text
      FROM nota_eventos n JOIN notas_fiscais nf ON nf.tenant_id = n.tenant_id AND nf.id = n.nota_id$q$;
  WHEN 'console' THEN
    base := $q$SELECT 'console'::text, p.id, p.ocorrido_em, p.empresa_id, NULL::uuid, 'dono'::text, p.ator_id,
      'console'::text, app_registro_codigo(p.alvo_tipo), NULL::uuid, 'plataforma'::text,
      app_registro_codigo(p.acao),
      CASE WHEN p.acao ~ '(^|[_.])(erro|falh)' THEN 'erro' WHEN p.acao ~ '(^|[_.])(recus|bloque|negad)' THEN 'aviso' ELSE 'info' END,
      CASE WHEN p.acao ~ '(^|[_.])(erro|falh)' THEN 'erro' WHEN p.acao ~ '(^|[_.])(recus|negad)' THEN 'recusado' ELSE 'ok' END,
      ''::text, coalesce(p.operacao_id, ''), p.operacao_id, ''::text
      FROM plataforma_auditoria p$q$;
  WHEN 'eventos' THEN
    base := format($q$SELECT 'eventos'::text, e.id, e.ocorrido_em, e.tenant_id, e.loja_id, coalesce(e.ator_tipo, 'sistema'), e.ator_id,
      app_registro_codigo(e.canal), app_registro_codigo(e.agregado), e.agregado_id, coalesce(%L::jsonb ->> e.agregado, 'outros'),
      app_registro_codigo(e.tipo), 'info'::text, 'ok'::text, ''::text, coalesce(e.operacao_id, ''), e.operacao_id, ''::text
      FROM eventos e$q$, areas);
  WHEN 'entregas' THEN
    base := $q$SELECT 'entregas'::text, g.evento_id, coalesce(g.entregue_em, e.ocorrido_em), g.tenant_id, e.loja_id, 'sistema'::text, NULL::uuid,
      ''::text, 'evento_entrega'::text, g.evento_id, 'tarefas'::text,
      'entrega.' || app_registro_codigo(g.consumidor),
      CASE WHEN g.estado = 'falhou' THEN 'erro' WHEN g.tentativas > 1 THEN 'aviso' ELSE 'info' END,
      CASE g.estado WHEN 'falhou' THEN 'erro' WHEN 'entregue' THEN 'ok' ELSE '' END,
      ''::text, coalesce(g.operacao_id, ''), g.operacao_id, e.operacao_id
      FROM evento_entregas g JOIN eventos e ON e.id = g.evento_id$q$;
  ELSE
    RAISE EXCEPTION 'fonte de registro desconhecida';
  END CASE;

  IF f ? 'de' THEN onde := onde || format(' AND r.quando >= %L::timestamptz', f->>'de'); END IF;
  IF f ? 'ate' THEN onde := onde || format(' AND r.quando < %L::timestamptz', f->>'ate'); END IF;
  IF f ? 'empresa' THEN onde := onde || format(' AND r.empresa = %L::uuid', f->>'empresa'); END IF;
  IF f ? 'lojas' THEN
    onde := onde || format(' AND (r.loja IS NULL OR r.loja = ANY(ARRAY(SELECT jsonb_array_elements_text(%L::jsonb))::uuid[]))', (f->'lojas')::text);
  END IF;
  IF f ? 'area' THEN onde := onde || format(' AND r.area = %L', f->>'area'); END IF;
  IF f ? 'gravidade' THEN onde := onde || format(' AND r.gravidade = %L', f->>'gravidade'); END IF;
  -- operacao_chave (e a origem, nas entregas) é a coluna crua, a que tem índice; operacao é o texto que sai
  IF f ? 'operacoes' THEN
    onde := onde || format(' AND r.operacao_chave = ANY(ARRAY(SELECT jsonb_array_elements_text(%L::jsonb)))', (f->'operacoes')::text);
  END IF;
  IF f ? 'origens' THEN
    onde := onde || format(' AND r.operacao_origem = ANY(ARRAY(SELECT jsonb_array_elements_text(%L::jsonb)))', (f->'origens')::text);
  END IF;
  IF f ? 'codigo' THEN
    onde := onde || format(' AND (r.operacao = %L OR r.acao = %L', f->>'codigo', f->>'codigo');
    IF f ? 'codigo_id' THEN onde := onde || format(' OR r.objeto = %L::uuid', f->>'codigo_id'); END IF;
    onde := onde || ')';
  END IF;
  -- texto livre: só códigos e os códigos cujos nomes em português casam (listas montadas pelo service)
  IF f ? 'q' THEN
    onde := onde || format(' AND (r.acao ILIKE %1$L OR r.area ILIKE %1$L OR r.objeto_tipo ILIKE %1$L OR r.operacao = %2$L OR r.objeto::text = lower(%2$L)'
      || ' OR r.objeto_tipo = ANY(ARRAY(SELECT jsonb_array_elements_text(%3$L::jsonb)))'
      || ' OR r.acao = ANY(ARRAY(SELECT jsonb_array_elements_text(%4$L::jsonb)))'
      || ' OR split_part(r.acao, ''.'', 2) = ANY(ARRAY(SELECT jsonb_array_elements_text(%5$L::jsonb))))',
      f->>'q_padrao', f->>'q', coalesce(f->'q_objetos', '[]'::jsonb)::text, coalesce(f->'q_pares', '[]'::jsonb)::text, coalesce(f->'q_acoes', '[]'::jsonb)::text);
  END IF;
  -- cursor: a ordem é (quando, fonte, id) decrescente; cur_rel diz onde esta fonte fica em relação à fonte do cursor
  IF f ? 'cur_em' THEN
    CASE f->>'cur_rel'
      WHEN 'antes' THEN onde := onde || format(' AND r.quando <= %L::timestamptz', f->>'cur_em');
      WHEN 'igual' THEN onde := onde || format(' AND (r.quando, r.id) < (%L::timestamptz, %L::uuid)', f->>'cur_em', f->>'cur_id');
      ELSE onde := onde || format(' AND r.quando < %L::timestamptz', f->>'cur_em');
    END CASE;
  END IF;

  RETURN 'SELECT * FROM (' || base || ') AS r(fonte, id, quando, empresa, loja, ator_tipo, ator_id, canal, objeto_tipo, objeto, area, acao, gravidade, resultado, codigo_erro, operacao, operacao_chave, operacao_origem)' || onde;
END $fn$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_registros_listar(p_fonte text, f jsonb, p_limite integer)
RETURNS TABLE (fonte text, id uuid, quando timestamptz, empresa uuid, loja uuid, ator_tipo text, ator_id uuid, canal text, objeto_tipo text, objeto uuid,
  area text, acao text, gravidade text, resultado text, codigo_erro text, operacao text, operacao_origem text)
LANGUAGE plpgsql STABLE SET search_path = public, pg_temp AS $fn$
BEGIN
  RETURN QUERY EXECUTE 'SELECT fonte, id, quando, empresa, loja, ator_tipo, ator_id, canal, objeto_tipo, objeto, area, acao, gravidade, resultado, codigo_erro, operacao, coalesce(operacao_origem, '''') FROM ('
    || app_registros_sql(p_fonte, f) || ') t ORDER BY '
    || CASE WHEN f->>'ordem' = 'asc' THEN 'quando, id' ELSE 'quando DESC, id DESC' END || ' LIMIT ' || greatest(0, least(p_limite, 10001));
END $fn$;
-- +goose StatementEnd

-- p_balde vazio: uma linha com o total, contando no máximo p_limite. Com 'hour' ou 'day': total por balde (Brasília), gravidade e área.
-- +goose StatementBegin
CREATE FUNCTION app_registros_contar(p_fonte text, f jsonb, p_balde text, p_limite integer)
RETURNS TABLE (balde timestamp, gravidade text, area text, total bigint)
LANGUAGE plpgsql STABLE SET search_path = public, pg_temp AS $fn$
BEGIN
  IF p_balde IN ('hour', 'day') THEN
    RETURN QUERY EXECUTE format('SELECT date_trunc(%L, t.quando AT TIME ZONE ''America/Sao_Paulo''), t.gravidade, t.area, count(*) FROM (', p_balde)
      || app_registros_sql(p_fonte, f) || ') t GROUP BY 1, 2, 3';
  ELSE
    RETURN QUERY EXECUTE 'SELECT NULL::timestamp, NULL::text, NULL::text, count(*) FROM (SELECT 1 FROM ('
      || app_registros_sql(p_fonte, f) || ') t LIMIT ' || greatest(1, p_limite) || ') u';
  END IF;
END $fn$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_console_registros_listar(p_fonte text, f jsonb, p_limite integer)
RETURNS TABLE (fonte text, id uuid, quando timestamptz, empresa uuid, loja uuid, ator_tipo text, ator_rotulo text, canal text, objeto_tipo text, objeto uuid,
  area text, acao text, gravidade text, resultado text, codigo_erro text, operacao text, operacao_origem text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT r.fonte, r.id, r.quando, r.empresa, r.loja, r.ator_tipo, coalesce(right(replace(r.ator_id::text, '-', ''), 4), ''), r.canal, r.objeto_tipo, r.objeto,
    r.area, r.acao, r.gravidade, r.resultado, r.codigo_erro, r.operacao, r.operacao_origem
  FROM app_registros_listar(p_fonte, f, p_limite) r
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_console_registros_contar(p_fonte text, f jsonb, p_balde text, p_limite integer)
RETURNS TABLE (balde timestamp, gravidade text, area text, total bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  -- os limites valem dentro da função, não só no service: período obrigatório de até 32 dias e teto de contagem
  IF NOT f ? 'de' OR coalesce((f->>'ate')::timestamptz, now()) - (f->>'de')::timestamptz > interval '32 days' THEN
    RAISE EXCEPTION 'contagem de registros sem período válido';
  END IF;
  RETURN QUERY SELECT * FROM app_registros_contar(p_fonte, f, p_balde, least(p_limite, 5001));
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_registros_sql(text, jsonb), app_registros_listar(text, jsonb, integer), app_registros_contar(text, jsonb, text, integer),
  app_console_registros_listar(text, jsonb, integer), app_console_registros_contar(text, jsonb, text, integer) FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    GRANT EXECUTE ON FUNCTION app_registro_codigo(text), app_registros_sql(text, jsonb), app_registros_listar(text, jsonb, integer),
      app_registros_contar(text, jsonb, text, integer) TO nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION app_console_registros_listar(text, jsonb, integer), app_console_registros_contar(text, jsonb, text, integer) TO nitrous_sys;

-- +goose Down
DROP FUNCTION app_console_registros_contar(text, jsonb, text, integer), app_console_registros_listar(text, jsonb, integer);
DROP FUNCTION app_registros_contar(text, jsonb, text, integer), app_registros_listar(text, jsonb, integer), app_registros_sql(text, jsonb), app_registro_codigo(text);
