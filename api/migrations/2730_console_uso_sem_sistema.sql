-- +goose Up
-- REG-06B: o que o sistema registra sozinho (ex.: e-mail com XML recebido) não é uso do produto; sem este filtro, uma empresa parada
-- deixaria de aparecer entre as «em risco» no console. Só o filtro muda.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_console_uso_modulos(p_dias integer) RETURNS TABLE (entidade text, eventos bigint, empresas integer, usuarios integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT a.entidade, count(*), count(DISTINCT a.tenant_id)::integer, count(DISTINCT a.ator_id)::integer
  FROM audit_log a WHERE a.ator_tipo <> 'sistema' AND a.created_at >= now() - make_interval(days => greatest(1, least(p_dias, 90))) GROUP BY a.entidade
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_console_uso_empresas(p_dias integer) RETURNS TABLE (empresa_id uuid, atual bigint, anterior bigint, usuarios_atual integer, ultima_em timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  WITH j AS (SELECT make_interval(days => greatest(1, least(p_dias, 45))) AS d)
  SELECT a.tenant_id,
         count(*) FILTER (WHERE a.created_at >= now() - (SELECT d FROM j)),
         count(*) FILTER (WHERE a.created_at < now() - (SELECT d FROM j)),
         count(DISTINCT a.ator_id) FILTER (WHERE a.created_at >= now() - (SELECT d FROM j))::integer,
         max(a.created_at)
  FROM audit_log a WHERE a.ator_tipo <> 'sistema' AND a.created_at >= now() - 2 * (SELECT d FROM j) GROUP BY a.tenant_id
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_console_uso_modulos(p_dias integer) RETURNS TABLE (entidade text, eventos bigint, empresas integer, usuarios integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT a.entidade, count(*), count(DISTINCT a.tenant_id)::integer, count(DISTINCT a.ator_id)::integer
  FROM audit_log a WHERE a.created_at >= now() - make_interval(days => greatest(1, least(p_dias, 90))) GROUP BY a.entidade
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_console_uso_empresas(p_dias integer) RETURNS TABLE (empresa_id uuid, atual bigint, anterior bigint, usuarios_atual integer, ultima_em timestamptz)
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
