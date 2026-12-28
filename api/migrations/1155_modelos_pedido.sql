-- MOD-01: modelos de orçamento e de venda (itens e observações salvos) para começar um pedido já preenchido.
-- O modelo não guarda preço: o preço vem da tabela da loja na hora de montar o pedido.
-- +goose Up
CREATE TABLE modelos_pedido (
  id                    uuid PRIMARY KEY,
  tenant_id             uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  etapa                 text NOT NULL CHECK (etapa IN ('orcamento','venda')),
  nome                  text NOT NULL CHECK (char_length(nome) BETWEEN 1 AND 80),
  loja_id               uuid REFERENCES lojas(id),
  observacoes           text NOT NULL DEFAULT '' CHECK (char_length(observacoes) <= 5000),
  observacoes_internas  text NOT NULL DEFAULT '' CHECK (char_length(observacoes_internas) <= 5000),
  created_by            uuid,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  deleted_at            timestamptz
);
CREATE UNIQUE INDEX modelos_pedido_nome ON modelos_pedido (tenant_id, etapa, lower(nome)) WHERE deleted_at IS NULL;

CREATE TABLE modelo_pedido_itens (
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  modelo_id      uuid NOT NULL REFERENCES modelos_pedido(id) ON DELETE CASCADE,
  ordem          int NOT NULL,
  item_id        uuid NOT NULL REFERENCES itens(id),
  detalhes       text NOT NULL DEFAULT '' CHECK (char_length(detalhes) <= 500),
  quantidade     numeric(14,3) NOT NULL CHECK (quantidade > 0),
  desconto       numeric(14,4) NOT NULL DEFAULT 0 CHECK (desconto >= 0),
  desconto_tipo  text NOT NULL DEFAULT 'percentual' CHECK (desconto_tipo IN ('valor','percentual')),
  PRIMARY KEY (modelo_id, ordem)
);
CREATE INDEX modelo_pedido_itens_item ON modelo_pedido_itens (tenant_id, item_id);

CREATE TRIGGER modelos_pedido_updated_at BEFORE UPDATE ON modelos_pedido FOR EACH ROW
  WHEN (OLD.* IS DISTINCT FROM NEW.*) EXECUTE FUNCTION app_avanca_versao_edicao();

ALTER TABLE modelos_pedido ENABLE ROW LEVEL SECURITY;
ALTER TABLE modelos_pedido FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON modelos_pedido USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE modelo_pedido_itens ENABLE ROW LEVEL SECURITY;
ALTER TABLE modelo_pedido_itens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON modelo_pedido_itens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE modelo_pedido_itens;
DROP TABLE modelos_pedido;
