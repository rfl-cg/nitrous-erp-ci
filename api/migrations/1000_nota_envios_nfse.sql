-- +goose Up
-- NFS-e por e-mail (NFSE-02): o histórico de envios da NF-e/NFC-e (nota_envios) passa a aceitar também a nota de serviço.
-- Cada linha pertence a exatamente um documento: nota_id (notas_fiscais) ou nota_servico_id (notas_servico).
ALTER TABLE nota_envios ALTER COLUMN nota_id DROP NOT NULL;
ALTER TABLE nota_envios ADD COLUMN nota_servico_id uuid REFERENCES notas_servico(id) ON DELETE CASCADE;
ALTER TABLE nota_envios ADD CONSTRAINT nota_envios_um_documento CHECK ((nota_id IS NULL) <> (nota_servico_id IS NULL));
CREATE INDEX nota_envios_nota_servico_idx ON nota_envios (tenant_id, nota_servico_id, created_at DESC) WHERE nota_servico_id IS NOT NULL;

SELECT app_fk_tenant();

-- +goose Down
DELETE FROM nota_envios WHERE nota_servico_id IS NOT NULL;
DROP INDEX nota_envios_nota_servico_idx;
ALTER TABLE nota_envios DROP CONSTRAINT nota_envios_um_documento;
ALTER TABLE nota_envios DROP COLUMN nota_servico_id;
ALTER TABLE nota_envios ALTER COLUMN nota_id SET NOT NULL;
