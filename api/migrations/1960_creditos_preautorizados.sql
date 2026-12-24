-- PERM-16b (Q9, aprovado em 02/12): crédito de aprovação pré-autorizado. O supervisor libera «até R$ X de desconto acima do limite, até tal data»,
-- opcionalmente só para um cliente ou uma loja. Cada pedido que usa o crédito reserva a parte dele (credito_preautorizado_usos); o saldo é o valor
-- menos os usos ativos, somados sob a trava da linha do crédito. Nasce desligado por empresa (acesso_config.credito_preautorizado): desligado,
-- nada muda. A imagem anterior continua funcionando (coluna com DEFAULT; tabelas novas).

-- +goose Up
ALTER TABLE acesso_config ADD COLUMN credito_preautorizado boolean NOT NULL DEFAULT false;

CREATE TABLE creditos_preautorizados (
  id uuid PRIMARY KEY,
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  vendedor_id uuid NOT NULL REFERENCES users(id),
  valor numeric(16,2) NOT NULL CHECK (valor > 0),
  validade date NOT NULL,
  cliente_id uuid REFERENCES pessoas(id),
  loja_id uuid REFERENCES lojas(id),
  motivo text NOT NULL DEFAULT '',
  criado_por uuid NOT NULL REFERENCES users(id),
  criado_por_nome text NOT NULL,
  criado_em timestamptz NOT NULL DEFAULT now(),
  revogado_em timestamptz,
  revogado_por uuid REFERENCES users(id),
  revogado_por_nome text NOT NULL DEFAULT '',
  CHECK (vendedor_id <> criado_por)
);
CREATE INDEX creditos_preautorizados_vendedor_idx ON creditos_preautorizados (tenant_id, vendedor_id, validade);
CREATE INDEX creditos_preautorizados_cliente_idx ON creditos_preautorizados (tenant_id, cliente_id);
CREATE INDEX creditos_preautorizados_loja_idx ON creditos_preautorizados (tenant_id, loja_id);
CREATE INDEX creditos_preautorizados_criado_idx ON creditos_preautorizados (tenant_id, criado_por);
CREATE INDEX creditos_preautorizados_revogado_idx ON creditos_preautorizados (tenant_id, revogado_por);

-- Uso por pedido. ativo = false: venda cancelada ou pedido excluído.
CREATE TABLE credito_preautorizado_usos (
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  credito_id uuid NOT NULL REFERENCES creditos_preautorizados(id),
  pedido_id uuid NOT NULL REFERENCES pedidos(id),
  valor numeric(16,2) NOT NULL CHECK (valor > 0),
  ativo boolean NOT NULL DEFAULT true,
  criado_em timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, credito_id, pedido_id)
);
CREATE INDEX credito_preautorizado_usos_pedido_idx ON credito_preautorizado_usos (tenant_id, pedido_id);

-- O pedido que usa crédito: de quem é o crédito e o que um gerente, uma aprovação ou quem tem limite para isso já liberou (em R$, por linha, no
-- desconto do pedido e no teto do mês). A reserva é sempre o excesso do pedido gravado menos o liberado.
CREATE TABLE credito_preautorizado_pedidos (
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  pedido_id uuid NOT NULL REFERENCES pedidos(id),
  vendedor_id uuid NOT NULL REFERENCES users(id),
  liberado jsonb NOT NULL,
  PRIMARY KEY (tenant_id, pedido_id)
);
CREATE INDEX credito_preautorizado_pedidos_vendedor_idx ON credito_preautorizado_pedidos (tenant_id, vendedor_id);

ALTER TABLE creditos_preautorizados ENABLE ROW LEVEL SECURITY;
ALTER TABLE creditos_preautorizados FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON creditos_preautorizados USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE credito_preautorizado_usos ENABLE ROW LEVEL SECURITY;
ALTER TABLE credito_preautorizado_usos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON credito_preautorizado_usos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE credito_preautorizado_pedidos ENABLE ROW LEVEL SECURITY;
ALTER TABLE credito_preautorizado_pedidos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON credito_preautorizado_pedidos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE ON creditos_preautorizados TO nitrous_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON credito_preautorizado_usos TO nitrous_app;
GRANT SELECT, INSERT, UPDATE ON credito_preautorizado_pedidos TO nitrous_app;
SELECT app_fk_tenant();

-- +goose Down
DROP TABLE credito_preautorizado_pedidos, credito_preautorizado_usos, creditos_preautorizados;
ALTER TABLE acesso_config DROP COLUMN credito_preautorizado;
