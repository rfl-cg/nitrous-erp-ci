-- +goose Up
-- OE-14: regras salvas da conciliação. Cada regra olha uma linha do extrato (texto da descrição, faixa de valor, sentido,
-- conta) e propõe o que fazer: criar o lançamento já baixado (categoria, centro de custo, forma, pessoa) ou baixar um
-- lançamento em aberto de valor igual (com tolerância). Valem na ordem (`ordem`): a primeira que casa.
-- As quatro regras da conta bancária (CPF/CNPJ, exata, aproximada, descrição) não mudam.

CREATE TABLE conciliacao_regras (
  id                uuid PRIMARY KEY,
  tenant_id         uuid NOT NULL REFERENCES tenants(id),
  conta_id          uuid REFERENCES contas_bancarias(id),
  nome              text NOT NULL,
  ordem             int NOT NULL DEFAULT 0,
  ativa             boolean NOT NULL DEFAULT true,
  texto             text NOT NULL DEFAULT '',
  sentido           text NOT NULL DEFAULT 'ambos' CHECK (sentido IN ('entrada','saida','ambos')),
  valor_min         numeric(14,2) CHECK (valor_min IS NULL OR valor_min >= 0),
  valor_max         numeric(14,2) CHECK (valor_max IS NULL OR valor_max >= 0),
  tolerancia        numeric(14,2) NOT NULL DEFAULT 0 CHECK (tolerancia >= 0),
  acao              text NOT NULL CHECK (acao IN ('criar','baixar')),
  plano_conta_id    uuid REFERENCES plano_contas(id),
  centro_custo_id   uuid REFERENCES centros_custo(id),
  forma_pagamento_id uuid REFERENCES formas_pagamento(id),
  pessoa_id         uuid REFERENCES pessoas(id),
  descricao_lanc    text NOT NULL DEFAULT '',
  automatica        boolean NOT NULL DEFAULT false,
  created_by        uuid,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  deleted_at        timestamptz,
  CHECK (valor_min IS NULL OR valor_max IS NULL OR valor_min <= valor_max),
  CHECK (texto <> '' OR valor_min IS NOT NULL OR valor_max IS NOT NULL),
  CHECK (acao <> 'criar' OR (plano_conta_id IS NOT NULL AND forma_pagamento_id IS NOT NULL))
);
CREATE INDEX ON conciliacao_regras (tenant_id, ordem, created_at) WHERE deleted_at IS NULL;

-- +goose StatementBegin
DO $$
BEGIN
  EXECUTE 'ALTER TABLE conciliacao_regras ENABLE ROW LEVEL SECURITY';
  EXECUTE 'CREATE POLICY tenant_isolation ON conciliacao_regras USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())';
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE conciliacao_regras CASCADE;
