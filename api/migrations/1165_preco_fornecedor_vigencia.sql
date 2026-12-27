-- +goose Up
-- FOR-01: preço do fornecedor com vigência, desconto e histórico. A linha item × fornecedor (item_fornecedores, OE-12) já tem preço,
-- prazo e quantidade mínima; ganha o período em que o preço vale (valido_de/valido_ate, ambos opcionais: sem datas vale sempre, como
-- antes) e o desconto percentual (o preço líquido é preço × (1 − desconto/100)). Cada mudança de preço, desconto ou vigência guarda
-- uma linha de histórico com o valor antigo, o novo e a origem (manual, xml ou compra).
ALTER TABLE item_fornecedores
  ADD COLUMN valido_de    date,
  ADD COLUMN valido_ate   date,
  ADD COLUMN desconto_pct numeric(5,2) CHECK (desconto_pct >= 0 AND desconto_pct <= 100),
  ADD CONSTRAINT item_fornecedores_vigencia CHECK (valido_de IS NULL OR valido_ate IS NULL OR valido_de <= valido_ate);

CREATE TABLE item_fornecedor_precos (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  item_id        uuid NOT NULL REFERENCES itens(id) ON DELETE CASCADE,
  fornecedor_id  uuid NOT NULL REFERENCES pessoas(id) ON DELETE CASCADE,
  preco_antigo   numeric(14,4),
  preco_novo     numeric(14,4),
  desconto_antigo numeric(5,2),
  desconto_novo   numeric(5,2),
  valido_de      date,
  valido_ate     date,
  origem         text NOT NULL CHECK (origem IN ('manual', 'xml', 'compra')),
  usuario_id     uuid REFERENCES users(id),
  em             timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX item_fornecedor_precos_item ON item_fornecedor_precos (tenant_id, item_id, em DESC);
ALTER TABLE item_fornecedor_precos ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_fornecedor_precos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON item_fornecedor_precos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE item_fornecedor_precos;
ALTER TABLE item_fornecedores DROP CONSTRAINT item_fornecedores_vigencia, DROP COLUMN desconto_pct, DROP COLUMN valido_ate, DROP COLUMN valido_de;
