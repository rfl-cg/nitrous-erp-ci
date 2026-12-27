-- CV-01: as únicas leituras entre empresas dos Canais de venda. O papel nitrous_sys (receptor público e trabalhadores) NÃO lê as
-- tabelas mkt_*; recebe só o que precisa, por funções SECURITY DEFINER (padrão de app_link_documento, 0038):
--  1. de quem é a conta externa do canal (o aviso chega sem empresa);
--  2. quais empresas têm trabalho vencido (avisos, jobs, consulta de reserva), sem dizer o que é;
--  3. o expurgo dos registros antigos.
-- Todo o resto roda como nitrous_app dentro da empresa, com RLS.
-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_mkt_conta_por_ext(p_canal text, p_ext text) RETURNS TABLE (o_tenant uuid, o_conta uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT c.tenant_id, c.id FROM mkt_contas c
  WHERE c.canal = p_canal AND c.ext_conta_id = p_ext AND c.situacao <> 'desconectada'
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_mkt_trabalho_vencido(p_limite int) RETURNS TABLE (o_tenant uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t FROM (
    SELECT a.tenant_id AS t, min(a.proxima_em) AS m FROM mkt_avisos a JOIN mkt_contas c ON c.id = a.conta_id AND c.situacao = 'conectada'
      WHERE (a.estado = 'pendente' AND a.proxima_em <= now()) OR (a.estado = 'reservado' AND a.reservado_ate < now()) GROUP BY a.tenant_id
    UNION ALL
    SELECT j.tenant_id, min(j.proxima_em) FROM mkt_jobs j JOIN mkt_contas c ON c.id = j.conta_id AND c.situacao = 'conectada'
      WHERE (j.estado = 'pendente' AND j.proxima_em <= now()) OR (j.estado = 'reservado' AND j.reservado_ate < now()) GROUP BY j.tenant_id
    UNION ALL
    SELECT c.tenant_id, min(coalesce(c.ultima_sync_em, 'epoch')) FROM mkt_contas c
      WHERE c.situacao = 'conectada'
        AND coalesce(c.ultima_sync_em, 'epoch') + make_interval(mins => greatest(coalesce(CASE WHEN c.config->>'sync_min' ~ '^[0-9]{1,4}$' THEN (c.config->>'sync_min')::int END, 15), 1)) <= now()
      GROUP BY c.tenant_id
  ) x GROUP BY t ORDER BY min(m) LIMIT greatest(p_limite, 1)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_mkt_expurgar(p_dias int) RETURNS bigint
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE n bigint := 0; k bigint;
BEGIN
  DELETE FROM mkt_avisos WHERE estado IN ('feito', 'falhou') AND recebido_em < now() - make_interval(days => greatest(p_dias, 1));
  GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
  DELETE FROM mkt_jobs WHERE estado IN ('feito', 'falhou') AND criado_em < now() - make_interval(days => greatest(p_dias, 1));
  GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
  DELETE FROM mkt_log WHERE em < now() - make_interval(days => greatest(p_dias, 1) * 3);
  GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
  DELETE FROM mkt_oauth_estados WHERE expira_em < now() - interval '1 day';
  GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
  RETURN n;
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION app_mkt_conta_por_ext(text, text), app_mkt_trabalho_vencido(int), app_mkt_expurgar(int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_mkt_conta_por_ext(text, text), app_mkt_trabalho_vencido(int), app_mkt_expurgar(int) TO nitrous_sys;

-- +goose Down
DROP FUNCTION app_mkt_expurgar(int);
DROP FUNCTION app_mkt_trabalho_vencido(int);
DROP FUNCTION app_mkt_conta_por_ext(text, text);
