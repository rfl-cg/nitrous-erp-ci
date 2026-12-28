-- +goose Up
ALTER TABLE mk_cota_diaria ADD COLUMN testes_por_empresa jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN pausa_ate timestamptz, ADD COLUMN pausa_motivo text NOT NULL DEFAULT '';

GRANT UPDATE (situacao,ultimo_erro) ON mk_envios TO nitrous_sys;
CREATE POLICY sys_mk_envios_abandonados ON mk_envios FOR UPDATE TO nitrous_sys
    USING (situacao='processando' AND tentar_em < now()-interval '5 minutes')
    WITH CHECK (situacao='erro' AND tentar_em < now()-interval '5 minutes');
CREATE INDEX mk_envios_processando ON mk_envios (tentar_em) WHERE situacao='processando';
CREATE INDEX pedidos_atribuicao_marketing ON pedidos (tenant_id, (coalesce(convertido_em,created_at)))
    WHERE deleted_at IS NULL AND etapa='venda';

-- O débito e a transição do envio são confirmados juntos na transação da empresa.
-- +goose StatementBegin
CREATE FUNCTION mk_reservar_envio(p_agora timestamptz) RETURNS boolean
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, public AS $$
    WITH reserva AS (
        INSERT INTO public.mk_cota_diaria(dia,enviados_promocao,ultima_empresa,ultima_tentativa)
        SELECT (p_agora AT TIME ZONE 'UTC')::date,1,public.app_tenant(),p_agora
        WHERE public.app_tenant() IS NOT NULL
        ON CONFLICT(dia) DO UPDATE SET enviados_promocao=mk_cota_diaria.enviados_promocao+1,
            ultima_empresa=excluded.ultima_empresa,ultima_tentativa=excluded.ultima_tentativa
        WHERE mk_cota_diaria.enviados_promocao < 300-greatest(30,mk_cota_diaria.enviados_sistema)
        RETURNING 1
    )
    SELECT EXISTS(SELECT FROM reserva)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION mk_reservar_envio(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION mk_reservar_envio(timestamptz) TO nitrous_app;

-- +goose Down
DROP FUNCTION mk_reservar_envio(timestamptz);
DROP INDEX mk_envios_processando, pedidos_atribuicao_marketing;
DROP POLICY sys_mk_envios_abandonados ON mk_envios;
REVOKE UPDATE (situacao,ultimo_erro) ON mk_envios FROM nitrous_sys;
ALTER TABLE mk_cota_diaria DROP COLUMN testes_por_empresa, DROP COLUMN pausa_ate, DROP COLUMN pausa_motivo;
