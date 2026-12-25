-- +goose Up
ALTER TABLE mk_envios ADD COLUMN cota_dia date;
UPDATE mk_envios SET cota_dia=(tentar_em AT TIME ZONE 'UTC')::date
    WHERE situacao='fila' AND tentativas > 0;

-- Reutiliza a reserva do destinatário no mesmo dia e registra cada tentativa para alternar as empresas.
-- +goose StatementBegin
CREATE FUNCTION mk_reservar_envio(p_agora timestamptz, p_envio uuid) RETURNS boolean
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, public AS $$
    WITH candidato AS (
        SELECT tenant_id,(p_agora AT TIME ZONE 'UTC')::date AS dia,
            CASE WHEN cota_dia=(p_agora AT TIME ZONE 'UTC')::date THEN 0 ELSE 1 END AS debito
        FROM public.mk_envios
        WHERE tenant_id=public.app_tenant() AND id=p_envio AND situacao='fila'
    ), reserva AS (
        INSERT INTO public.mk_cota_diaria(dia,enviados_promocao,ultima_empresa,ultima_tentativa)
        SELECT dia,debito,tenant_id,p_agora FROM candidato
        ON CONFLICT(dia) DO UPDATE SET enviados_promocao=mk_cota_diaria.enviados_promocao+excluded.enviados_promocao,
            ultima_empresa=excluded.ultima_empresa,ultima_tentativa=excluded.ultima_tentativa
        WHERE excluded.enviados_promocao=0 OR mk_cota_diaria.enviados_promocao < 300-greatest(30,mk_cota_diaria.enviados_sistema)
        RETURNING 1
    )
    SELECT EXISTS(SELECT FROM reserva)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION mk_reservar_envio(timestamptz,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION mk_reservar_envio(timestamptz,uuid) TO nitrous_app;

-- +goose Down
DROP FUNCTION mk_reservar_envio(timestamptz,uuid);
ALTER TABLE mk_envios DROP COLUMN cota_dia;
