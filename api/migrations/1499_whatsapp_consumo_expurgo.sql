-- WA-03: (1) o expurgo dos códigos de verificação antigos roda como nitrous_sys e precisa apagar `codigos_envios` (que ele só lia, inseria e
-- atualizava; `codigos_verificacao` já tinha o DELETE da 0262); (2) o painel de consumo do console lê só agregados (dia, finalidade, canal,
-- situação, quantidade), pelas funções SECURITY DEFINER abaixo: nenhum destino, hash, nome nem id de pessoa sai delas.
-- +goose Up
GRANT DELETE ON codigos_envios TO nitrous_sys;
CREATE POLICY sys_apagar ON codigos_envios FOR DELETE TO nitrous_sys USING (true);

-- +goose StatementBegin
CREATE FUNCTION app_console_codigos_consumo(p_dias integer) RETURNS TABLE (dia date, finalidade text, canal text, status text, total integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT (criado_em AT TIME ZONE 'America/Sao_Paulo')::date, finalidade, canal, status, count(*)::int
  FROM codigos_envios
  WHERE criado_em >= (date_trunc('day', now() AT TIME ZONE 'America/Sao_Paulo') - make_interval(days => greatest(p_dias, 1) - 1)) AT TIME ZONE 'America/Sao_Paulo'
  GROUP BY 1, 2, 3, 4
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION app_console_whatsapp_turnos(p_dias integer) RETURNS TABLE (dia date, tipo text, total integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT (criado_em AT TIME ZONE 'America/Sao_Paulo')::date, tipo, count(*)::int
  FROM whatsapp_turnos
  WHERE criado_em >= (date_trunc('day', now() AT TIME ZONE 'America/Sao_Paulo') - make_interval(days => greatest(p_dias, 1) - 1)) AT TIME ZONE 'America/Sao_Paulo'
  GROUP BY 1, 2
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_console_codigos_consumo(integer), app_console_whatsapp_turnos(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_codigos_consumo(integer), app_console_whatsapp_turnos(integer) TO nitrous_sys;

-- +goose Down
DROP FUNCTION app_console_whatsapp_turnos(integer), app_console_codigos_consumo(integer);
DROP POLICY sys_apagar ON codigos_envios;
REVOKE DELETE ON codigos_envios FROM nitrous_sys;
