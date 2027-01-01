-- +goose Up
-- Etapa 3.2: Balcão (PDV) — caixa (abertura, sangria, reforço, fechamento com conferência), venda balcão
-- (o mesmo documento "pedidos", origem balcao), vendas em espera, troco e balanças.

CREATE TABLE caixas (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL REFERENCES tenants(id),
  loja_id          uuid NOT NULL REFERENCES lojas(id),
  numero           bigint NOT NULL,
  operador_id      uuid,
  operador_nome    text NOT NULL,
  aberto_em        timestamptz NOT NULL DEFAULT now(),
  fechado_em       timestamptz,
  valor_abertura   numeric(14,2) NOT NULL DEFAULT 0,
  conferencia      jsonb,
  UNIQUE (tenant_id, loja_id, numero)
);
-- um caixa aberto por operador e loja
CREATE UNIQUE INDEX caixas_aberto_uq ON caixas (tenant_id, loja_id, operador_id) WHERE fechado_em IS NULL;

CREATE TABLE caixa_movimentos (
  id                uuid PRIMARY KEY,
  tenant_id         uuid NOT NULL REFERENCES tenants(id),
  caixa_id          uuid NOT NULL REFERENCES caixas(id) ON DELETE CASCADE,
  tipo              text NOT NULL CHECK (tipo IN ('abertura','sangria','reforco','venda','troco','estorno','fechamento')),
  forma_id          uuid REFERENCES formas_pagamento(id),
  valor             numeric(14,2) NOT NULL,
  pedido_id         uuid REFERENCES pedidos(id) ON DELETE SET NULL,
  gerar_financeiro  boolean NOT NULL DEFAULT false,
  observacao        text,
  ator_nome         text,
  created_at        timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ON caixa_movimentos (tenant_id, caixa_id, created_at);

ALTER TABLE pedidos ADD COLUMN caixa_id uuid REFERENCES caixas(id);
ALTER TABLE pedidos ADD COLUMN troco numeric(14,2) NOT NULL DEFAULT 0;
ALTER TABLE pedidos ADD COLUMN em_espera boolean NOT NULL DEFAULT false;
ALTER TABLE pedido_parcelas ADD COLUMN pagamento int; -- agrupa as parcelas de um mesmo pagamento do PDV

CREATE TABLE balancas (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  padrao      text NOT NULL CHECK (padrao IN ('A','B','C','D','E')),
  lojas       uuid[] NOT NULL DEFAULT '{}',
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

-- código que a balança usa para o produto pesado
ALTER TABLE itens ADD COLUMN codigo_balanca text;
CREATE UNIQUE INDEX itens_codigo_balanca_uq ON itens (tenant_id, codigo_balanca) WHERE codigo_balanca IS NOT NULL AND deleted_at IS NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['caixas','caixa_movimentos','balancas'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- O grupo Vendedor passa a vender no balcão.
UPDATE grupos_acesso
SET permissoes = permissoes || ARRAY['vendas.balcao.vender']
WHERE nome = 'Vendedor' AND NOT sistema AND NOT ('vendas.balcao.vender' = ANY(permissoes));

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE pedidos DROP COLUMN caixa_id, DROP COLUMN troco, DROP COLUMN em_espera;
ALTER TABLE pedido_parcelas DROP COLUMN pagamento;
ALTER TABLE itens DROP COLUMN codigo_balanca;
DROP TABLE balancas, caixa_movimentos, caixas CASCADE;
