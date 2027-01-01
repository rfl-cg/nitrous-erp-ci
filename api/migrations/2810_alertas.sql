-- REG-07 e CD-43: alertas de padrões fora do comum e os canais de aviso do dono. Tabelas da plataforma (sem tenant_id de RLS),
-- fechadas ao papel da aplicação. As detecções saem de uma função SECURITY DEFINER que devolve só contagens, o id da empresa,
-- a área e códigos: o nitrous_sys não ganha SELECT em tabela de empresa, e nada lê dados, nome, texto ou motivo.
-- +goose Up
CREATE TABLE plataforma_deteccoes (
  chave         text PRIMARY KEY CHECK (length(chave) BETWEEN 3 AND 300),
  item          text NOT NULL CHECK (item IN ('backup','erro_novo','erros_repetidos','exclusao','acesso','integracao','tarefa','ideia')),
  nivel         text NOT NULL CHECK (nivel IN ('critico','atencao','info')),
  titulo        text NOT NULL,
  detalhe       text NOT NULL DEFAULT '',
  area_registro text NOT NULL DEFAULT '', -- filtro «área» da Central de registros
  empresa_id    uuid,                     -- sem FK: o aviso sobrevive à empresa
  codigo        text NOT NULL DEFAULT '', -- código do problema no Sentry
  primeiro_em   timestamptz NOT NULL,
  resolvido_em  timestamptz,
  entregue_em   timestamptz               -- nulo: ainda falta enviar pelos canais novos (ou o horário de silêncio segurou)
);
CREATE INDEX plataforma_deteccoes_recentes ON plataforma_deteccoes (primeiro_em DESC);

-- Aparelhos do dono que recebem a notificação do console.
CREATE TABLE plataforma_push_aparelhos (
  id        uuid PRIMARY KEY,
  user_id   uuid NOT NULL,
  endpoint  text NOT NULL UNIQUE CHECK (length(endpoint) <= 2000),
  p256dh    text NOT NULL,
  auth      text NOT NULL,
  nome      text NOT NULL,
  criado_em timestamptz NOT NULL
);

-- +goose StatementBegin
DO $$ DECLARE t text; BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_deteccoes','plataforma_push_aparelhos'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_deteccoes TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_push_aparelhos TO nitrous_sys;

-- As condições que estão acontecendo em p_agora. Os limiares vêm do service (um arquivo de constantes), em p_limites; p_erros é o
-- filtro das fontes da Central de registros (o mapa de área das entidades). Nenhum id de pessoa sai.
--  * erro_repetido: mesma área e mesma ação com gravidade erro na janela; erro_pico: a última hora comparada com a média das 24 anteriores.
--  * exclusao e acesso: contagem por empresa do ator que mais fez (o ator fica dentro da função).
--  * integracao: só falhas há mais de p horas e uma falha nas últimas p horas (para abrir); integracao_segue: as abertas que não se resolveram.
-- +goose StatementBegin
CREATE FUNCTION app_console_alertas_padroes(p_agora timestamptz, p_limites jsonb, p_areas jsonb)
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
REVOKE ALL ON FUNCTION app_console_alertas_padroes(timestamptz, jsonb, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_alertas_padroes(timestamptz, jsonb, jsonb) TO nitrous_sys;

INSERT INTO plataforma_config (chave, valor) VALUES ('alertas_canais', '{"versao":1}') ON CONFLICT (chave) DO NOTHING;
SELECT app_fk_tenant();

-- +goose Down
DELETE FROM plataforma_config WHERE chave = 'alertas_canais';
DROP FUNCTION app_console_alertas_padroes(timestamptz, jsonb, jsonb);
DROP TABLE plataforma_push_aparelhos, plataforma_deteccoes;
