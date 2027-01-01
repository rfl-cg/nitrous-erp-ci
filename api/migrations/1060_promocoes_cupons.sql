-- OE-22 / LX-10: promoções e cupons que APLICAM o preço no pedido (decisão do Rafael, 16/11/2026).
-- Nada a ver com as promoções de e-mail (marketing). Ordem de cálculo no servidor: preço da tabela (OE-24) → promoção de maior
-- prioridade → cupom. O desconto promocional é rateado nas linhas (nunca vira linha negativa) e fica separado do desconto manual.
-- +goose Up
CREATE TABLE promocoes (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome          text NOT NULL,
  tipo          text NOT NULL CHECK (tipo IN ('percentual','preco_fixo','leve_n_pague_m','combo')),
  escopo        text NOT NULL CHECK (escopo IN ('item','grupo','pedido')),
  valor         numeric(14,4) NOT NULL DEFAULT 0 CHECK (valor >= 0),   -- percentual: 0–100; preco_fixo: preço unitário; combo: preço do combo
  leve_n        integer CHECK (leve_n IS NULL OR leve_n >= 2),
  pague_m       integer CHECK (pague_m IS NULL OR pague_m >= 0),
  qtd_minima    numeric(14,3) NOT NULL DEFAULT 0 CHECK (qtd_minima >= 0),
  valor_minimo  numeric(14,2) NOT NULL DEFAULT 0 CHECK (valor_minimo >= 0),
  inicio        date,
  fim           date,
  prioridade    integer NOT NULL DEFAULT 0,
  destaque      boolean NOT NULL DEFAULT false,                         -- «Ação da Semana»
  ativo         boolean NOT NULL DEFAULT true,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  CHECK (fim IS NULL OR inicio IS NULL OR fim >= inicio),
  CHECK (tipo <> 'percentual' OR valor <= 100),
  CHECK ((tipo = 'leve_n_pague_m') = (leve_n IS NOT NULL AND pague_m IS NOT NULL)),
  CHECK (leve_n IS NULL OR pague_m < leve_n),
  CHECK (tipo <> 'combo' OR escopo = 'item')
);
CREATE INDEX promocoes_vigencia_idx ON promocoes (tenant_id, prioridade DESC) WHERE ativo;

-- alvos: item_id (o produto, ou uma variação exata) ou grupo_id; no combo, qtd é a quantidade de cada componente
CREATE TABLE promocao_itens (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  promocao_id  uuid NOT NULL REFERENCES promocoes(id) ON DELETE CASCADE,
  item_id      uuid REFERENCES itens(id) ON DELETE CASCADE,
  grupo_id     uuid REFERENCES grupos_produtos(id) ON DELETE CASCADE,
  qtd          numeric(14,3) NOT NULL DEFAULT 1 CHECK (qtd > 0),
  CHECK ((item_id IS NULL) <> (grupo_id IS NULL))
);
CREATE INDEX promocao_itens_promocao_idx ON promocao_itens (promocao_id);
CREATE INDEX promocao_itens_item_idx ON promocao_itens (item_id) WHERE item_id IS NOT NULL;

-- sem linhas aqui = todas as lojas
CREATE TABLE promocao_lojas (
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  promocao_id  uuid NOT NULL REFERENCES promocoes(id) ON DELETE CASCADE,
  loja_id      uuid NOT NULL REFERENCES lojas(id) ON DELETE CASCADE,
  PRIMARY KEY (promocao_id, loja_id)
);

CREATE TABLE cupons (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  codigo       text NOT NULL CHECK (codigo = upper(btrim(codigo)) AND codigo <> ''),
  descricao    text,
  tipo         text NOT NULL CHECK (tipo IN ('percentual','valor')),
  valor        numeric(14,2) NOT NULL CHECK (valor > 0),
  valor_minimo numeric(14,2) NOT NULL DEFAULT 0 CHECK (valor_minimo >= 0),
  limite_usos  integer CHECK (limite_usos IS NULL OR limite_usos > 0),
  usos         integer NOT NULL DEFAULT 0 CHECK (usos >= 0),           -- mantido pelo gatilho de cupom_usos
  inicio       date,
  fim          date,
  ativo        boolean NOT NULL DEFAULT true,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (fim IS NULL OR inicio IS NULL OR fim >= inicio),
  CHECK (tipo <> 'percentual' OR valor <= 100)
);
CREATE UNIQUE INDEX cupons_codigo_uq ON cupons (tenant_id, codigo);

ALTER TABLE pedidos ADD COLUMN cupom_id uuid REFERENCES cupons(id);
ALTER TABLE pedidos ADD COLUMN promo_versao smallint NOT NULL DEFAULT 0;   -- 0 = pedido de antes das promoções: nunca é refeito sozinho

-- um uso por pedido (idempotente: gravar o mesmo pedido de novo não gasta outro uso)
CREATE TABLE cupom_usos (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  cupom_id   uuid NOT NULL REFERENCES cupons(id),
  pedido_id  uuid NOT NULL REFERENCES pedidos(id) ON DELETE CASCADE,
  valor      numeric(14,2) NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (cupom_id, pedido_id)
);
CREATE INDEX cupom_usos_pedido_idx ON cupom_usos (pedido_id);

-- +goose StatementBegin
CREATE FUNCTION cupom_usos_conta() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    UPDATE cupons SET usos = usos + 1, updated_at = now() WHERE id = NEW.cupom_id;
    RETURN NEW;
  END IF;
  UPDATE cupons SET usos = greatest(usos - 1, 0), updated_at = now() WHERE id = OLD.cupom_id;
  RETURN OLD;
END $$;
-- +goose StatementEnd
CREATE TRIGGER cupom_usos_conta AFTER INSERT OR DELETE ON cupom_usos FOR EACH ROW EXECUTE FUNCTION cupom_usos_conta();

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['promocoes','promocao_itens','promocao_lojas','cupons','cupom_usos'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE cupom_usos;
DROP FUNCTION cupom_usos_conta();
ALTER TABLE pedidos DROP COLUMN promo_versao, DROP COLUMN cupom_id;
DROP TABLE cupons;
DROP TABLE promocao_lojas;
DROP TABLE promocao_itens;
DROP TABLE promocoes;
