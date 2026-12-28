-- X-36: vínculo de transações de pagamento iniciadas antes da nota (grupo YC, NT 2026.006 v1.01; tabela de meios do IT 2026.001 v1.01).
-- `fiscal_transacoes_pagamento` guarda cada transação (Pix dinâmico, boleto, TED...) com o identificador no prestador de pagamento, o
-- meio, o CNPJ do recebedor e a base do CNPJ do PSP. A nota aponta para ela pelo `transacao_id` do pagamento (JSON `pagamentos`).
-- `fiscal_lojas.vincular_pagamento` liga o grupo YC no XML da loja. Desligado por padrão: em 2026 o grupo é opcional e preparatório,
-- e a ativação oficial (split payment) está prevista para 2027.

-- +goose Up
ALTER TABLE fiscal_lojas ADD COLUMN vincular_pagamento boolean NOT NULL DEFAULT false;

CREATE TABLE fiscal_transacoes_pagamento (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id           uuid NOT NULL REFERENCES lojas(id),
  id_transacao      text NOT NULL CHECK (char_length(id_transacao) BETWEEN 2 AND 35 AND id_transacao = btrim(id_transacao)),
  tp_meio_pgto      text NOT NULL CHECK (tp_meio_pgto IN ('15','17','18','20','23','24')),
  cnpj_receb        text NOT NULL CHECK (cnpj_receb ~ '^[0-9A-Z]{12}[0-9]{2}$'),
  cnpj_base_psp     text NOT NULL CHECK (cnpj_base_psp ~ '^[0-9A-Z]{8}$'),
  valor             numeric(14,2) CHECK (valor IS NULL OR valor > 0),
  origem            text NOT NULL DEFAULT 'manual' CHECK (origem IN ('manual','banco_api_pix','boleto','link_pagamento')),
  banco_api_pix_id  uuid REFERENCES banco_api_pix(id) ON DELETE SET NULL,
  observacao        text NOT NULL DEFAULT '' CHECK (char_length(observacao) <= 200),
  created_by        uuid,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, loja_id, id_transacao)
);
CREATE INDEX fiscal_transacoes_pagamento_loja ON fiscal_transacoes_pagamento (tenant_id, loja_id, created_at DESC);
CREATE TRIGGER fiscal_transacoes_pagamento_updated_at BEFORE UPDATE ON fiscal_transacoes_pagamento FOR EACH ROW EXECUTE FUNCTION app_toca_updated_at();
ALTER TABLE fiscal_transacoes_pagamento ENABLE ROW LEVEL SECURITY;
ALTER TABLE fiscal_transacoes_pagamento FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fiscal_transacoes_pagamento USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON fiscal_transacoes_pagamento TO nitrous_app;

-- Acelera as consultas `pagamentos @> [{transacao_id}]` (contagem de notas por transação e conferência de reuso).
CREATE INDEX notas_fiscais_pagamentos_gin ON notas_fiscais USING gin (pagamentos jsonb_path_ops);

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE fiscal_transacoes_pagamento;
ALTER TABLE fiscal_lojas DROP COLUMN vincular_pagamento;
