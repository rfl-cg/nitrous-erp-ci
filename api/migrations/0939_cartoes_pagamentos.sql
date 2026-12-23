-- CON-01: o depósito da adquirente (Payments do arquivo) e a linha do extrato do banco com que ele casa (conciliação).
-- +goose Up
CREATE TABLE cartao_pagamentos (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id          uuid NOT NULL REFERENCES lojas(id),
  adquirente       text NOT NULL,
  chave            text NOT NULL,
  data             date NOT NULL,
  valor            numeric(14,2) NOT NULL,
  carteira         text NOT NULL DEFAULT '',
  banco            text NOT NULL DEFAULT '',
  agencia          text NOT NULL DEFAULT '',
  conta            text NOT NULL DEFAULT '',
  arquivo_id       uuid REFERENCES cartao_arquivos(id) ON DELETE SET NULL,
  -- linha do extrato do banco que recebeu este depósito
  extrato_linha_id uuid REFERENCES extrato_linhas(id) ON DELETE SET NULL,
  conciliado_em    timestamptz,
  conciliado_por   text NOT NULL DEFAULT '',
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, adquirente, chave)
);
CREATE INDEX cartao_pagamentos_data ON cartao_pagamentos (tenant_id, loja_id, data DESC);
CREATE INDEX cartao_pagamentos_pendentes ON cartao_pagamentos (tenant_id, data) WHERE extrato_linha_id IS NULL;
CREATE UNIQUE INDEX cartao_pagamentos_linha_uq ON cartao_pagamentos (tenant_id, extrato_linha_id) WHERE extrato_linha_id IS NOT NULL;
ALTER TABLE cartao_pagamentos ENABLE ROW LEVEL SECURITY;
ALTER TABLE cartao_pagamentos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cartao_pagamentos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON cartao_pagamentos TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE cartao_pagamentos;
