-- +goose Up
-- OE-12 (reposição) e OE-13 (recebimento parcial).
-- OE-12: o fornecedor do produto ganha preço, prazo de entrega e quantidade mínima (todos opcionais; o preço e a quantidade
-- mínima valem na unidade de estoque). A sugestão de compra os usa e cai em padrões quando faltam.
ALTER TABLE item_fornecedores
  ADD COLUMN preco      numeric(14,4) CHECK (preco >= 0),
  ADD COLUMN prazo_dias integer       CHECK (prazo_dias BETWEEN 0 AND 365),
  ADD COLUMN qtd_minima numeric(14,3) CHECK (qtd_minima >= 0);

-- OE-13: a linha da compra guarda quanto já chegou pelos recebimentos parciais (na unidade da compra). Compra que deu entrada
-- inteira pela situação (estoque_lancado) segue como sempre: o recebido dela é a quantidade toda, calculado na leitura.
ALTER TABLE compra_itens
  ADD COLUMN qtd_recebida numeric(14,3) NOT NULL DEFAULT 0 CHECK (qtd_recebida >= 0 AND qtd_recebida <= quantidade);

-- Um recebimento é uma chegada de mercadoria: vários itens, uma entrada de estoque por item.
CREATE TABLE compra_recebimentos (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  loja_id       uuid NOT NULL REFERENCES lojas(id),
  codigo        bigint NOT NULL,
  compra_id     uuid NOT NULL REFERENCES compras(id),
  nfe_numero    text,
  observacao    text,
  ator_nome     text,
  created_by    uuid,
  created_at    timestamptz NOT NULL DEFAULT now(),
  estornado_em  timestamptz,
  estornado_por text,
  UNIQUE (tenant_id, loja_id, codigo)
);
CREATE INDEX ON compra_recebimentos (tenant_id, compra_id);
CREATE INDEX ON compra_recebimentos (tenant_id, loja_id, created_at DESC);

CREATE TABLE compra_recebimento_itens (
  tenant_id            uuid NOT NULL REFERENCES tenants(id),
  recebimento_id       uuid NOT NULL REFERENCES compra_recebimentos(id) ON DELETE CASCADE,
  ordem                int NOT NULL,
  compra_ordem         int NOT NULL,
  item_id              uuid NOT NULL REFERENCES itens(id),
  quantidade           numeric(14,3) NOT NULL CHECK (quantidade > 0),   -- unidade da compra
  qtd_estoque          numeric(14,3) NOT NULL CHECK (qtd_estoque > 0),  -- unidade de estoque (quantidade × fator)
  custo_unit           numeric(14,4) NOT NULL CHECK (custo_unit >= 0),  -- custo por unidade de estoque
  custo_medio_aplicado boolean NOT NULL DEFAULT false,                  -- esta entrada atualizou o custo médio (o estorno o desfaz)
  PRIMARY KEY (recebimento_id, ordem)
);
CREATE INDEX ON compra_recebimento_itens (tenant_id, recebimento_id, compra_ordem);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['compra_recebimentos','compra_recebimento_itens'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON compra_recebimentos, compra_recebimento_itens TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE compra_recebimento_itens, compra_recebimentos CASCADE;
ALTER TABLE compra_itens DROP COLUMN qtd_recebida;
ALTER TABLE item_fornecedores DROP COLUMN qtd_minima, DROP COLUMN prazo_dias, DROP COLUMN preco;
