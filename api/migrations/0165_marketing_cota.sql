-- +goose Up
ALTER TABLE mk_cota_diaria ADD COLUMN ultima_tentativa timestamptz;
ALTER TABLE mk_campanhas ADD COLUMN prioritaria boolean NOT NULL DEFAULT false, ADD COLUMN publico_estimado integer NOT NULL DEFAULT 0;
GRANT SELECT (prioritaria,publico_estimado) ON mk_campanhas TO nitrous_sys;
GRANT SELECT (campanha_id,situacao,tentar_em) ON mk_envios TO nitrous_sys;

-- +goose StatementBegin
CREATE FUNCTION mk_remover_dados_cliente() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.papel = 'cliente' AND OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL THEN
    UPDATE mk_envios
       SET cliente_id=NULL, email=id::text || '@removido.invalid', html='',
           situacao=CASE WHEN situacao='fila' THEN 'recusado' ELSE situacao END
     WHERE cliente_id=OLD.id;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER mk_remover_dados_cliente AFTER UPDATE OF deleted_at ON pessoas
FOR EACH ROW EXECUTE FUNCTION mk_remover_dados_cliente();

SELECT app_fk_tenant();

-- +goose Down
DROP TRIGGER mk_remover_dados_cliente ON pessoas;
DROP FUNCTION mk_remover_dados_cliente();
ALTER TABLE mk_cota_diaria DROP COLUMN ultima_tentativa;
ALTER TABLE mk_campanhas DROP COLUMN prioritaria, DROP COLUMN publico_estimado;
REVOKE SELECT (campanha_id,situacao,tentar_em) ON mk_envios FROM nitrous_sys;
