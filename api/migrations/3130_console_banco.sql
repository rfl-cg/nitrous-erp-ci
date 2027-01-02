-- CD-29: banco do console. Índices sem uso e consultas bloqueadas por função SECURITY DEFINER que não devolve texto de consulta
-- (o texto de pg_stat_activity traz os valores digitados), e a medição diária do tamanho de cada empresa, para o crescimento.
-- +goose Up
SET LOCAL lock_timeout = '10s';

CREATE TABLE plataforma_empresa_tamanho (
  dia         date NOT NULL,
  empresa_id  uuid NOT NULL, -- sem FK: a medição é da plataforma e não impede excluir a empresa
  bytes       bigint NOT NULL CHECK (bytes >= 0),
  PRIMARY KEY (empresa_id, dia)
);
ALTER TABLE plataforma_empresa_tamanho ENABLE ROW LEVEL SECURITY;
ALTER TABLE plataforma_empresa_tamanho FORCE ROW LEVEL SECURITY;
CREATE POLICY sys_console ON plataforma_empresa_tamanho FOR ALL TO nitrous_sys USING (true) WITH CHECK (true);
REVOKE ALL ON plataforma_empresa_tamanho FROM PUBLIC;
-- +goose StatementBegin
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON plataforma_empresa_tamanho FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, DELETE ON plataforma_empresa_tamanho TO nitrous_sys;

-- Índices que nunca foram lidos desde a última zeragem das estatísticas. Chave primária, única e de exclusão ficam de fora:
-- existem para garantir regra, não para acelerar leitura.
-- +goose StatementBegin
CREATE FUNCTION app_console_indices_sem_uso(p_limite integer)
RETURNS TABLE (indice text, tabela text, bytes bigint, desde timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT s.indexrelname::text, s.relname::text, pg_relation_size(s.indexrelid),
         (SELECT d.stats_reset FROM pg_stat_database d WHERE d.datname = current_database())
  FROM pg_stat_user_indexes s JOIN pg_index i ON i.indexrelid = s.indexrelid
  WHERE s.schemaname = 'public' AND s.idx_scan = 0 AND NOT i.indisunique AND NOT i.indisprimary AND NOT i.indisexclusion
  ORDER BY pg_relation_size(s.indexrelid) DESC, s.indexrelname
  LIMIT greatest(1, least(p_limite, 50))
$$;
-- +goose StatementEnd

-- Consultas esperando outra liberar um bloqueio. Sai só o comando (SELECT, UPDATE...), há quanto tempo e quantas a seguram.
-- +goose StatementBegin
CREATE FUNCTION app_console_consultas_travadas(p_limite integer)
RETURNS TABLE (processo integer, operacao text, segundos integer, bloqueada_por integer)
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT a.pid, upper(coalesce(substring(ltrim(a.query) FROM '^[A-Za-z]+'), '')),
         greatest(extract(epoch FROM clock_timestamp() - coalesce(a.query_start, a.state_change)), 0)::integer,
         cardinality(pg_blocking_pids(a.pid))
  FROM pg_stat_activity a
  WHERE a.datname = current_database() AND a.wait_event_type = 'Lock' AND cardinality(pg_blocking_pids(a.pid)) > 0
  ORDER BY 3 DESC, 1
  LIMIT greatest(1, least(p_limite, 50))
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_console_indices_sem_uso(integer), app_console_consultas_travadas(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_indices_sem_uso(integer), app_console_consultas_travadas(integer) TO nitrous_sys;
SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_console_indices_sem_uso(integer), app_console_consultas_travadas(integer);
DROP TABLE plataforma_empresa_tamanho;
