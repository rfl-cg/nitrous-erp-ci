-- OE-24: regras de preço por tabela (vigência, quantidade mínima e alcance por item, variação, categoria, marca ou geral).
-- Uma tabela sem regras continua valendo como sempre: o preço é o de item_precos.
-- Alcance (do mais específico ao mais geral): item (a linha exata) > variacao (todas as variações de um produto) > categoria
-- (grupo de produtos) > marca (campo extra «marca») > geral.
-- +goose Up
CREATE TABLE tabela_preco_regras (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  tabela_id    uuid NOT NULL REFERENCES tabelas_preco(id) ON DELETE CASCADE,
  escopo       text NOT NULL CHECK (escopo IN ('item','variacao','categoria','marca','geral')),
  item_id      uuid REFERENCES itens(id) ON DELETE CASCADE,
  grupo_id     uuid REFERENCES grupos_produtos(id) ON DELETE CASCADE,
  marca        text,
  cliente_id   uuid REFERENCES pessoas(id) ON DELETE CASCADE,   -- vazio = qualquer cliente
  qtd_minima   numeric(14,3) NOT NULL DEFAULT 0 CHECK (qtd_minima >= 0),
  inicio       date,
  fim          date,
  prioridade   integer NOT NULL DEFAULT 0,
  tipo_ajuste  text NOT NULL CHECK (tipo_ajuste IN ('valor','percentual')),  -- valor = preço fixo; percentual = ± % sobre o preço da tabela
  valor        numeric(14,4) NOT NULL,
  ativo        boolean NOT NULL DEFAULT true,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (fim IS NULL OR inicio IS NULL OR fim >= inicio),
  CHECK (tipo_ajuste <> 'valor' OR valor >= 0),
  CHECK ((escopo IN ('item','variacao')) = (item_id IS NOT NULL)),
  CHECK ((escopo = 'categoria') = (grupo_id IS NOT NULL)),
  CHECK ((escopo = 'marca') = (coalesce(marca, '') <> ''))
);
CREATE INDEX tabela_preco_regras_tabela_idx ON tabela_preco_regras (tenant_id, tabela_id) WHERE ativo;
CREATE INDEX tabela_preco_regras_item_idx ON tabela_preco_regras (item_id) WHERE item_id IS NOT NULL;
ALTER TABLE tabela_preco_regras ENABLE ROW LEVEL SECURITY;
ALTER TABLE tabela_preco_regras FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tabela_preco_regras USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE tabela_preco_regras;
