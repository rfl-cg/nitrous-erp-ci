-- CV-10: o expurgo periódico dos canais (app_mkt_expurgar, chamado pelo trabalhador) passa a apagar também os arquivos de
-- etiquetas vencidos (mkt_etiquetas_lotes, bytea). Antes eles só saíam quando alguém gerava outro lote da mesma empresa.
-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_mkt_expurgar(p_dias int) RETURNS bigint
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
  DELETE FROM mkt_etiquetas_lotes WHERE expira_em < now();
  GET DIAGNOSTICS k = ROW_COUNT; n := n + k;
  RETURN n;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_mkt_expurgar(p_dias int) RETURNS bigint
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
