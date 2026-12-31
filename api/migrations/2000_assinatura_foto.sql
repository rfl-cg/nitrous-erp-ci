-- +goose Up
-- LX-11 (campo-55): foto da fachada colhida junto da assinatura presencial. Opcional, JPEG já reduzido no aparelho (até 400 KB, o mesmo
-- teto da foto do check-in). Retenção de 12 meses (LGPD), como a foto da visita: depois sai só a foto; a assinatura fica.
ALTER TABLE assinaturas ADD COLUMN foto bytea CHECK (octet_length(foto) <= 409600);
CREATE INDEX assinaturas_foto_retencao ON assinaturas (tenant_id, created_at) WHERE foto IS NOT NULL;

-- A rotina de retenção só precisa saber, entre empresas, QUAIS têm foto vencida (não vê foto nem assinatura); o apagamento roda sob RLS.
-- +goose StatementBegin
CREATE FUNCTION app_empresas_fotos_assinatura(agora timestamptz) RETURNS TABLE(tenant_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=public,pg_temp AS $$
 SELECT DISTINCT a.tenant_id FROM assinaturas a WHERE a.foto IS NOT NULL AND a.created_at < agora - interval '12 months'
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_empresas_fotos_assinatura(timestamptz) FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname='nitrous_sys') THEN
   GRANT EXECUTE ON FUNCTION app_empresas_fotos_assinatura(timestamptz) TO nitrous_sys;
 END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION app_empresas_fotos_assinatura(timestamptz);
ALTER TABLE assinaturas DROP COLUMN foto;
