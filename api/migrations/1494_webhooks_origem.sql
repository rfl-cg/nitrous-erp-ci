-- +goose Up
-- CON-06: webhook criado pela automação aberta (Zapier, Make, n8n) pelos endpoints de assinatura. Os manuais seguem «manual».
-- Mesma tabela e mesmo motor de entrega dos webhooks de saída (W-03): sem tabela nova, então a RLS e a FK composta já valem.
ALTER TABLE webhooks ADD COLUMN origem text NOT NULL DEFAULT 'manual' CHECK (origem IN ('manual', 'zapier', 'make', 'n8n', 'outro'));
CREATE INDEX webhooks_origem_idx ON webhooks (tenant_id, origem) WHERE origem <> 'manual';

-- +goose Down
DROP INDEX webhooks_origem_idx;
ALTER TABLE webhooks DROP COLUMN origem;
