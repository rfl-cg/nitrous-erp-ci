-- OE-21: custo médio por loja e histórico de reavaliação.
-- O custo de cada produto passa a existir por loja (as lojas são CNPJs diferentes e compram em épocas e preços diferentes).
-- item_lojas.custo_medio é o custo da loja; NULL = a loja ainda não tem custo próprio e usa o do cadastro (itens.custo +
-- despesas), exatamente como era antes. O custo da empresa (itens.custo / itens.custo_medio) continua como estava.
-- custo_historico é o razão das mudanças de custo (antes, depois, quem, quando, origem): só acrescenta.

-- +goose Up
ALTER TABLE item_lojas ADD COLUMN custo_medio numeric(14,4) CHECK (custo_medio IS NULL OR custo_medio >= 0);

CREATE TABLE custo_historico (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  loja_id       uuid NOT NULL REFERENCES lojas(id),
  item_id       uuid NOT NULL REFERENCES itens(id),
  custo_antes   numeric(14,4),
  custo_depois  numeric(14,4) NOT NULL CHECK (custo_depois >= 0),
  saldo         numeric(14,3),
  origem        text NOT NULL CHECK (origem IN ('inicial','compra','estorno_compra','devolucao_compra','transferencia','devolucao','estorno_venda','reavaliacao')),
  origem_id     uuid,
  origem_numero bigint,
  descricao     text,
  motivo        text,
  ator_id       uuid,
  ator_nome     text,
  created_at    timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX custo_historico_item_idx ON custo_historico (tenant_id, item_id, loja_id, created_at DESC);
CREATE INDEX custo_historico_origem_idx ON custo_historico (tenant_id, origem, created_at DESC);
ALTER TABLE custo_historico ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON custo_historico USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
-- o histórico só acrescenta: a aplicação não altera nem apaga
GRANT SELECT, INSERT ON custo_historico TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE custo_historico;
ALTER TABLE item_lojas DROP COLUMN custo_medio;
