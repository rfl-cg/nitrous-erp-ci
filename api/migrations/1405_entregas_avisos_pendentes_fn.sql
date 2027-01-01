-- ENT-10: o aviso de saída que não terminou (processo caiu, tempo estourou) é retomado por um job, não mais de carona na leitura do
-- acompanhamento. A função devolve só os ids das empresas com carga marcada (`aviso_saida_pendente`) que saiu entre um dia e um minuto
-- atrás; o job usa o papel nitrous_sys apenas para isso e trabalha em cada empresa sob RLS (mesmo modelo da 0865). Sem tabela nova.
-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_entregas_avisos_pendentes(agora timestamptz) RETURNS TABLE (tenant_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT DISTINCT e.tenant_id FROM entregas e
  WHERE e.aviso_saida_pendente AND e.saiu_em < agora - interval '1 minute' AND e.saiu_em > agora - interval '1 day'
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_entregas_avisos_pendentes(timestamptz) FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_sys') THEN
    GRANT EXECUTE ON FUNCTION app_entregas_avisos_pendentes(timestamptz) TO nitrous_sys;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION app_entregas_avisos_pendentes(timestamptz);
