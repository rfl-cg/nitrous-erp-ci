-- REG-01 (LX-13b): regras de venda por funcionário, além do teto de desconto que já mora em funcionarios.desconto_max_pct.
-- Tudo nasce desligado: sem linha, ou com campos vazios, não há regra. O servidor impõe (vendas.ConferirRegrasVendedor).
--   pedido_minimo: valor mínimo do pedido (R$); preco_travado: o vendedor não altera o unitário da tabela;
--   max_parcelas: teto de parcelas; formas/tabelas permitidas: vazio = todas.

-- +goose Up
CREATE TABLE funcionario_regras_venda (
  funcionario_id uuid PRIMARY KEY REFERENCES funcionarios(id) ON DELETE CASCADE,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  pedido_minimo  numeric(14,2) CHECK (pedido_minimo IS NULL OR pedido_minimo >= 0),
  preco_travado  boolean NOT NULL DEFAULT false,
  max_parcelas   int CHECK (max_parcelas IS NULL OR max_parcelas BETWEEN 1 AND 120),
  updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE funcionario_regra_formas (
  funcionario_id uuid NOT NULL REFERENCES funcionarios(id) ON DELETE CASCADE,
  forma_id       uuid NOT NULL REFERENCES formas_pagamento(id) ON DELETE CASCADE,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  PRIMARY KEY (funcionario_id, forma_id)
);

CREATE TABLE funcionario_regra_tabelas (
  funcionario_id uuid NOT NULL REFERENCES funcionarios(id) ON DELETE CASCADE,
  tabela_id      uuid NOT NULL REFERENCES tabelas_preco(id) ON DELETE CASCADE,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  PRIMARY KEY (funcionario_id, tabela_id)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['funcionario_regras_venda', 'funcionario_regra_formas', 'funcionario_regra_tabelas'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE funcionario_regra_tabelas;
DROP TABLE funcionario_regra_formas;
DROP TABLE funcionario_regras_venda;
