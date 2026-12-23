-- OE-02: custo de compra completo. Por linha da compra: o rateio do frete e dos impostos do cabeçalho (R$) e o fator da
-- embalagem (quantas unidades de estoque tem 1 unidade comprada). Os padrões (0 e 1) deixam toda compra antiga igual.

-- +goose Up
ALTER TABLE compra_itens
  ADD COLUMN rateio numeric(14,2) NOT NULL DEFAULT 0 CHECK (rateio >= 0),
  ADD COLUMN fator  numeric(14,4) NOT NULL DEFAULT 1 CHECK (fator > 0),
  -- a entrada desta linha atualizou o custo médio do produto (regra "médio"): só então o estorno tem o que desfazer
  ADD COLUMN custo_medio_aplicado boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE compra_itens DROP COLUMN custo_medio_aplicado, DROP COLUMN fator, DROP COLUMN rateio;
