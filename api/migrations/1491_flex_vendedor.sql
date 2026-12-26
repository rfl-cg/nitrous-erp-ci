-- CRM-G11: saldo flex do vendedor. Livro-razão imutável por vendedor e por mês (America/Sao_Paulo): o saldo é a soma dos movimentos
-- do mês corrente e zera na virada do mês (o mês novo começa sem movimento). Desligado por padrão.
--   verba_faturamento      % do faturado (venda) que entra na verba do mês
--   credito_acima_tabela   vender acima do preço da tabela credita a diferença
--   consumo_desconto       desconto além do teto do vendedor consome o saldo (negativo); reduzir o desconto devolve (positivo)
--   ajuste_gestor          ajuste manual do gestor, sempre com motivo
-- +goose Up
-- +goose StatementBegin
-- o mês do saldo flex: vira à meia-noite de Brasília (não à do servidor)
CREATE FUNCTION flex_periodo(ts timestamptz DEFAULT now()) RETURNS date LANGUAGE sql IMMUTABLE PARALLEL SAFE AS
$$ SELECT date_trunc('month', ts AT TIME ZONE 'America/Sao_Paulo')::date $$;
-- +goose StatementEnd

CREATE TABLE flex_config (
  id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id             uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  ativo                 boolean NOT NULL DEFAULT false,
  verba_pct             numeric(5,2) NOT NULL DEFAULT 0 CHECK (verba_pct >= 0 AND verba_pct <= 100),
  credita_acima_tabela  boolean NOT NULL DEFAULT true,
  updated_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id)
);
ALTER TABLE flex_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE flex_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON flex_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE flex_movimentos (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  funcionario_id uuid NOT NULL REFERENCES funcionarios(id),
  periodo        date NOT NULL DEFAULT flex_periodo(),
  tipo           text NOT NULL CHECK (tipo IN ('verba_faturamento', 'credito_acima_tabela', 'consumo_desconto', 'ajuste_gestor')),
  valor          numeric(14,2) NOT NULL CHECK (valor <> 0),
  pedido_id      uuid REFERENCES pedidos(id),
  motivo         text,
  ator_id        uuid,
  ator_nome      text NOT NULL DEFAULT '',
  criado_em      timestamptz NOT NULL DEFAULT now(),
  CHECK (periodo = date_trunc('month', periodo)::date),
  CHECK ((tipo = 'ajuste_gestor') = (pedido_id IS NULL)),
  CHECK (tipo <> 'ajuste_gestor' OR coalesce(btrim(motivo), '') <> '')
);
CREATE INDEX flex_movimentos_saldo_idx ON flex_movimentos (tenant_id, funcionario_id, periodo, criado_em);
CREATE INDEX flex_movimentos_pedido_idx ON flex_movimentos (tenant_id, pedido_id) WHERE pedido_id IS NOT NULL;
ALTER TABLE flex_movimentos ENABLE ROW LEVEL SECURITY;
ALTER TABLE flex_movimentos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON flex_movimentos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
-- imutável: a aplicação só acrescenta; correção é um movimento novo
REVOKE UPDATE, DELETE ON flex_movimentos FROM nitrous_app;

-- preço de referência (tabela ou regra) da linha no momento em que foi gravada: base do crédito «vendeu acima da tabela».
-- Vazio = flex desligado na gravação ou linha de embalagem.
ALTER TABLE pedido_itens ADD COLUMN preco_ref numeric(14,4);

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE pedido_itens DROP COLUMN preco_ref;
DROP TABLE flex_movimentos;
DROP TABLE flex_config;
DROP FUNCTION flex_periodo(timestamptz);
