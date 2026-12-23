-- +goose Up
ALTER TABLE notas_fiscais
 ADD COLUMN contingencia_em timestamptz,
 ADD COLUMN contingencia_nota jsonb,
 ADD COLUMN normal_enviada_em timestamptz,
 ADD COLUMN contingencia_substituta_id uuid REFERENCES notas_fiscais(id);
UPDATE notas_fiscais SET normal_enviada_em=coalesce(transmitindo_desde,emissao)
 WHERE modelo=65 AND forma_emissao=1 AND chave IS NOT NULL AND (emissao_incerta OR cstat IS NOT NULL);
-- A tentativa normal substituída por contingência sai do índice de nota ativa do pedido: só a substituta conta.
DROP INDEX notas_fiscais_pedido_ativo_uq;
CREATE UNIQUE INDEX notas_fiscais_pedido_ativo_uq ON notas_fiscais(tenant_id,pedido_id,modelo)
 WHERE pedido_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada') AND contingencia_substituta_id IS NULL;
CREATE INDEX notas_contingencia_pendente ON notas_fiscais(tenant_id,loja_id,contingencia_em,id)
 WHERE forma_emissao=9 AND status IN ('rascunho','rejeitada') AND deleted_at IS NULL;
-- Original autorizada depois de substituída: o outro ramo da fila de contingências.
CREATE INDEX notas_substituida_autorizada ON notas_fiscais(tenant_id,loja_id,id)
 WHERE contingencia_substituta_id IS NOT NULL AND status='autorizada' AND deleted_at IS NULL;
SELECT app_fk_tenant();
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM notas_fiscais WHERE contingencia_substituta_id IS NOT NULL) THEN
  RAISE EXCEPTION 'Nao reverta a contingencia com documentos substitutos existentes';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX notas_fiscais_pedido_ativo_uq;
CREATE UNIQUE INDEX notas_fiscais_pedido_ativo_uq ON notas_fiscais(tenant_id,pedido_id,modelo)
 WHERE pedido_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada');
DROP INDEX notas_substituida_autorizada;
DROP INDEX notas_contingencia_pendente;
ALTER TABLE notas_fiscais DROP COLUMN contingencia_substituta_id, DROP COLUMN normal_enviada_em, DROP COLUMN contingencia_em, DROP COLUMN contingencia_nota;
