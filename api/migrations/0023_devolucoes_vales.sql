-- +goose Up
-- Etapa 3.3: trocas, devoluções e vale-compras.
-- A devolução volta itens de uma venda (estoque pela mesma porta, origem "devolucao") e devolve o valor em
-- dinheiro (estorno, saindo do caixa aberto) ou em vale-compra. O vale-compra tem código e saldo, e vira
-- forma de pagamento da modalidade "vale" na venda e no PDV.

-- NULL = ainda não houve baixa; [] = linha que não movimentou estoque.
-- Quantidades totais e custos efetivamente usados, por linha, preservam a composição histórica do kit.
ALTER TABLE pedido_itens ADD COLUMN estoque_baixado jsonb;

CREATE TABLE vales_compra (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  codigo         text NOT NULL,
  cliente_id     uuid REFERENCES pessoas(id),
  valor_inicial  numeric(14,2) NOT NULL CHECK (valor_inicial > 0),
  saldo          numeric(14,2) NOT NULL CHECK (saldo >= 0),
  origem         text NOT NULL CHECK (origem IN ('avulso','devolucao')),
  ativo          boolean NOT NULL DEFAULT true,
  observacao     text,
  busca          text NOT NULL DEFAULT '',
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, codigo)
);
CREATE INDEX ON vales_compra (tenant_id, cliente_id);

CREATE TABLE devolucoes (
  id                uuid PRIMARY KEY,
  tenant_id         uuid NOT NULL REFERENCES tenants(id),
  loja_id           uuid NOT NULL REFERENCES lojas(id),
  codigo            bigint NOT NULL,
  pedido_id         uuid NOT NULL REFERENCES pedidos(id),
  cliente_id        uuid REFERENCES pessoas(id),
  tipo              text NOT NULL CHECK (tipo IN ('devolucao','troca')),
  destino           text NOT NULL CHECK (destino IN ('estorno','vale')),
  situacao          text NOT NULL DEFAULT 'concluida' CHECK (situacao IN ('concluida')),
  valor             numeric(14,2) NOT NULL CHECK (valor >= 0),
  vale_id           uuid REFERENCES vales_compra(id),
  caixa_id          uuid REFERENCES caixas(id),
  estoque_devolvido boolean NOT NULL DEFAULT false,
  observacao        text,
  busca             text NOT NULL DEFAULT '',
  ator_nome         text,
  created_by        uuid,
  created_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, loja_id, codigo)
);
CREATE INDEX ON devolucoes (tenant_id, loja_id, created_at DESC);
CREATE INDEX ON devolucoes (tenant_id, pedido_id);

CREATE TABLE devolucao_itens (
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  devolucao_id   uuid NOT NULL REFERENCES devolucoes(id) ON DELETE CASCADE,
  ordem          int NOT NULL,
  pedido_ordem   int NOT NULL,
  item_id        uuid NOT NULL REFERENCES itens(id),
  quantidade     numeric(14,3) NOT NULL CHECK (quantidade > 0),
  valor          numeric(14,2) NOT NULL CHECK (valor >= 0),
  PRIMARY KEY (devolucao_id, ordem)
);
CREATE INDEX ON devolucao_itens (tenant_id, devolucao_id, pedido_ordem);

CREATE TABLE vale_movimentos (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  vale_id       uuid NOT NULL REFERENCES vales_compra(id) ON DELETE CASCADE,
  tipo          text NOT NULL CHECK (tipo IN ('credito','uso','estorno_uso','cancelamento')),
  valor         numeric(14,2) NOT NULL CHECK (valor > 0),
  saldo_apos    numeric(14,2) NOT NULL,
  pedido_id     uuid REFERENCES pedidos(id),
  devolucao_id  uuid REFERENCES devolucoes(id),
  observacao    text,
  ator_nome     text,
  created_at    timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX ON vale_movimentos (tenant_id, vale_id, created_at);
CREATE INDEX ON vale_movimentos (tenant_id, pedido_id) WHERE pedido_id IS NOT NULL;

-- a parcela paga com vale guarda qual vale foi usado
ALTER TABLE pedido_parcelas ADD COLUMN vale_id uuid REFERENCES vales_compra(id);

-- a devolução devolve estoque pela mesma porta do resto (mantém todas as origens já existentes, inclusive as da OS)
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','os','estorno_os','devolucao'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['vales_compra','devolucoes','devolucao_itens','vale_movimentos'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- O vale-compra é a forma de pagamento da modalidade "vale": uma por empresa, criada aqui e no cadastro de empresa nova.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_vales(t uuid) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM formas_pagamento WHERE tenant_id = t AND tipo = 'vale') THEN
    RETURN;
  END IF;
  INSERT INTO formas_pagamento (id, tenant_id, nome, tipo, disponivel_em, ordem)
  VALUES (gen_random_uuid(), t, 'Vale-compra', 'vale', 'receber', (SELECT coalesce(max(ordem), 0) + 1 FROM formas_pagamento WHERE tenant_id = t))
  ON CONFLICT DO NOTHING;
END $$;
-- +goose StatementEnd

SELECT app_seed_vales(id) FROM tenants;

-- O grupo Vendedor passa a ver e registrar devoluções e a consultar vales.
UPDATE grupos_acesso
SET permissoes = permissoes || ARRAY['vendas.devolucoes.ver','vendas.devolucoes.criar','vendas.vales.ver']
WHERE nome = 'Vendedor' AND NOT sistema AND NOT ('vendas.devolucoes.ver' = ANY(permissoes));

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE pedido_itens DROP COLUMN estoque_baixado;
ALTER TABLE pedido_parcelas DROP COLUMN vale_id;
DROP TABLE vale_movimentos, devolucao_itens, devolucoes, vales_compra CASCADE;
DROP FUNCTION app_seed_vales(uuid);
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','os','estorno_os'));
