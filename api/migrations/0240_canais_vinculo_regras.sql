-- CV-04: vínculo dos anúncios com os produtos (origem, motivo), regras por anúncio (enviar estoque e preço, pausar a sincronização,
-- preço fixo, quantidade fixa) e o estado do preço calculado pela regra do canal. Só colunas novas: as tabelas e as policies já existem (0236).
-- +goose Up
ALTER TABLE mkt_anuncios
  ADD COLUMN vinculo_origem text NOT NULL DEFAULT '' CHECK (vinculo_origem IN ('', 'sku', 'ean', 'manual')),
  ADD COLUMN vinculo_motivo text NOT NULL DEFAULT '',
  ADD COLUMN envia_estoque  boolean NOT NULL DEFAULT true,
  ADD COLUMN envia_preco    boolean NOT NULL DEFAULT false,
  ADD COLUMN sync_pausada   boolean NOT NULL DEFAULT false,
  ADD COLUMN preco_fixo     numeric(14,2) CHECK (preco_fixo IS NULL OR preco_fixo > 0),
  ADD COLUMN qtd_fixa       int CHECK (qtd_fixa IS NULL OR qtd_fixa >= 0),
  ADD COLUMN preco_esperado numeric(14,2),
  ADD COLUMN preco_status   text NOT NULL DEFAULT '' CHECK (preco_status IN ('', 'ok', 'divergente', 'abaixo_margem', 'sem_preco')),
  ADD COLUMN preco_motivo   text NOT NULL DEFAULT '';
CREATE INDEX mkt_anuncios_conta_vinculo ON mkt_anuncios (tenant_id, conta_id, vinculo);

ALTER TABLE mkt_variacoes
  ADD COLUMN vinculo        text NOT NULL DEFAULT 'sem' CHECK (vinculo IN ('ok', 'sem', 'divergente')),
  ADD COLUMN vinculo_origem text NOT NULL DEFAULT '' CHECK (vinculo_origem IN ('', 'sku', 'ean', 'manual')),
  ADD COLUMN vinculo_motivo text NOT NULL DEFAULT '',
  ADD COLUMN envia          boolean NOT NULL DEFAULT true;
UPDATE mkt_variacoes SET vinculo = 'ok' WHERE item_id IS NOT NULL;

-- +goose Down
ALTER TABLE mkt_variacoes DROP COLUMN envia, DROP COLUMN vinculo_motivo, DROP COLUMN vinculo_origem, DROP COLUMN vinculo;
DROP INDEX mkt_anuncios_conta_vinculo;
ALTER TABLE mkt_anuncios DROP COLUMN preco_motivo, DROP COLUMN preco_status, DROP COLUMN preco_esperado, DROP COLUMN qtd_fixa, DROP COLUMN preco_fixo,
  DROP COLUMN sync_pausada, DROP COLUMN envia_preco, DROP COLUMN envia_estoque, DROP COLUMN vinculo_motivo, DROP COLUMN vinculo_origem;
