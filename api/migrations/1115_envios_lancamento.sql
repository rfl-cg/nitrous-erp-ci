-- +goose Up
-- O histórico de envios (nota_envios, da migration 0028) passa a valer também para o lançamento financeiro:
-- cada linha pertence a uma nota OU a um lançamento, e ganha o documento enviado (recibo, fatura, boleto, pix).
ALTER TABLE nota_envios ALTER COLUMN nota_id DROP NOT NULL;
ALTER TABLE nota_envios ADD COLUMN lancamento_id uuid REFERENCES lancamentos(id) ON DELETE CASCADE;
ALTER TABLE nota_envios ADD COLUMN documento text NOT NULL DEFAULT '';
ALTER TABLE nota_envios ADD CONSTRAINT nota_envios_dono_ck CHECK (num_nonnulls(nota_id, lancamento_id) = 1);
CREATE INDEX nota_envios_lancamento_idx ON nota_envios (tenant_id, lancamento_id, created_at DESC) WHERE lancamento_id IS NOT NULL;

SELECT app_fk_tenant();

-- +goose Down
DELETE FROM nota_envios WHERE nota_id IS NULL;
DROP INDEX nota_envios_lancamento_idx;
ALTER TABLE nota_envios DROP CONSTRAINT nota_envios_dono_ck;
ALTER TABLE nota_envios DROP COLUMN documento;
ALTER TABLE nota_envios DROP COLUMN lancamento_id;
ALTER TABLE nota_envios ALTER COLUMN nota_id SET NOT NULL;
