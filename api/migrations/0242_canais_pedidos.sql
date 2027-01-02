-- CV-05: pedidos dos canais. O elo entre o pedido do canal e o pedido de venda do Nitrous (mkt_pedidos), o mapa de status do canal
-- para a situação da venda (mkt_status_mapa) e a origem «canal» (pedidos.canal_origem) no próprio pedido. docs/modulos/canais-venda.md §3.7 e §4.
-- +goose Up
ALTER TABLE pedidos ADD COLUMN canal_origem text NOT NULL DEFAULT 'normal' CHECK (canal_origem IN ('normal', 'canal'));

-- Um pedido do canal por (conta, id externo): a importação é idempotente. Sem pedido_id o pedido ficou parado numa pendência (item
-- sem vínculo, cliente que não deu para criar…) e é refeito a cada consulta, sem perder o que o canal informou. Nada do documento do
-- comprador fica aqui: ele vai para o cadastro do cliente.
CREATE TABLE mkt_pedidos (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id         uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  ext_pedido_id    text NOT NULL,
  ext_pack_id      text NOT NULL DEFAULT '',
  ext_envio_id     text NOT NULL DEFAULT '',
  pedido_id        uuid REFERENCES pedidos(id),
  status_canal     text NOT NULL DEFAULT '',
  comprador_apelido text NOT NULL DEFAULT '',
  criado_canal_em  timestamptz,
  bruto            numeric(14,2) NOT NULL DEFAULT 0,
  frete_comprador  numeric(14,2) NOT NULL DEFAULT 0,
  comissao         numeric(14,2) NOT NULL DEFAULT 0,
  tarifa_fixa      numeric(14,2) NOT NULL DEFAULT 0,
  frete_vendedor   numeric(14,2) NOT NULL DEFAULT 0,
  liquido          numeric(14,2) NOT NULL DEFAULT 0,
  itens            jsonb NOT NULL DEFAULT '[]',
  pendencia        text NOT NULL DEFAULT '',
  pendencia_codigo text NOT NULL DEFAULT '' CHECK (pendencia_codigo IN ('', 'sem_itens', 'item_sem_vinculo', 'cliente', 'situacao', 'estoque', 'financeiro', 'erro')),
  cancelado_em     timestamptz,
  nota_id          uuid REFERENCES notas_fiscais(id),
  nfe_enviada_em   timestamptz,
  nfe_erro         text NOT NULL DEFAULT '',
  importando_ate   timestamptz,
  importado_em     timestamptz NOT NULL DEFAULT now(),
  atualizado_em    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (conta_id, ext_pedido_id)
);
CREATE INDEX mkt_pedidos_pedido ON mkt_pedidos (tenant_id, pedido_id) WHERE pedido_id IS NOT NULL;
CREATE INDEX mkt_pedidos_pendentes ON mkt_pedidos (tenant_id, conta_id) WHERE pendencia <> '' AND pedido_id IS NULL;
CREATE INDEX mkt_pedidos_lista ON mkt_pedidos (tenant_id, conta_id, criado_canal_em DESC);
ALTER TABLE mkt_pedidos ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_pedidos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_pedidos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Mapa configurável: cada status do canal (texto neutro do conector: pago, cancelado…) leva a uma situação de venda. Sem linha para
-- um status, o padrão do sistema vale (veja canais/pedidos_status.go).
CREATE TABLE mkt_status_mapa (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id      uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  status_canal  text NOT NULL CHECK (char_length(status_canal) BETWEEN 1 AND 40),
  situacao_id   uuid NOT NULL REFERENCES situacoes_pedido(id),
  UNIQUE (conta_id, status_canal)
);
ALTER TABLE mkt_status_mapa ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_status_mapa FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_status_mapa USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mkt_status_mapa;
DROP TABLE mkt_pedidos;
ALTER TABLE pedidos DROP COLUMN canal_origem;
