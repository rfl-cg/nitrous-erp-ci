-- nota-55: veículo, reboques e retenções na NF-e, «Regras por NCM» e textos de e-mail da NF-e e da NFS-e.
-- As duas chaves nascem desligadas (só o administrador liga): com elas desligadas a nota sai como antes. Colunas novas com
-- padrão ou anuláveis que o código antigo não lê, para a volta de versão (rollback) seguir funcionando.
-- +goose Up
ALTER TABLE tenant_config
  ADD COLUMN IF NOT EXISTS nfe_transporte_retencoes boolean NOT NULL DEFAULT false,
  ADD COLUMN IF NOT EXISTS fiscal_regras_ncm boolean NOT NULL DEFAULT false;

-- Retenção de tributos federais da NF-e (total/retTrib). Veículo, reboques e retenção do ICMS do frete ficam em `transporte`.
ALTER TABLE notas_fiscais ADD COLUMN IF NOT EXISTS retencoes_federais jsonb;

-- Terceiro nível da regra fiscal: vale para o produto sem regra própria e sem regra no grupo dele.
CREATE TABLE fiscal_regras_ncm (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  ncm         text NOT NULL CHECK (ncm ~ '^[0-9]{8}$'),
  regras      jsonb NOT NULL DEFAULT '[]'::jsonb,
  created_by  uuid,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, ncm)
);
CREATE TRIGGER fiscal_regras_ncm_updated_at BEFORE UPDATE ON fiscal_regras_ncm FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
ALTER TABLE fiscal_regras_ncm ENABLE ROW LEVEL SECURITY;
ALTER TABLE fiscal_regras_ncm FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fiscal_regras_ncm USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

ALTER TABLE modelos_email DROP CONSTRAINT modelos_email_modelo_check;
ALTER TABLE modelos_email ADD CONSTRAINT modelos_email_modelo_check CHECK (modelo IN ('cotacao','compra','boleto','link_pagamento','pix','nfe','nfse'));

SELECT app_fk_tenant();

-- +goose Down
DELETE FROM modelos_email WHERE modelo IN ('nfe','nfse');
ALTER TABLE modelos_email DROP CONSTRAINT modelos_email_modelo_check;
ALTER TABLE modelos_email ADD CONSTRAINT modelos_email_modelo_check CHECK (modelo IN ('cotacao','compra','boleto','link_pagamento','pix'));
DROP TABLE fiscal_regras_ncm;
ALTER TABLE notas_fiscais DROP COLUMN IF EXISTS retencoes_federais;
ALTER TABLE tenant_config DROP COLUMN IF EXISTS fiscal_regras_ncm, DROP COLUMN IF EXISTS nfe_transporte_retencoes;
