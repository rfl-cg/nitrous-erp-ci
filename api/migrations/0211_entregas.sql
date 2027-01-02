-- LX-07: entregas. A carga (entrega) reúne vendas faturadas que o entregador leva no carro; cada venda é uma parada. A separação
-- registra o que realmente foi para o carro (não altera a venda). A prova de entrega (foto, assinatura, hora e ponto GPS) e o
-- recebimento na porta ficam na parada; o Financeiro e a situação da venda são acertados pelos mesmos services de sempre.
-- +goose Up
CREATE TABLE entregas (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id          uuid NOT NULL REFERENCES lojas(id),
  numero           bigint NOT NULL,
  entregador_id    uuid NOT NULL REFERENCES funcionarios(id),
  conta_id         uuid REFERENCES contas_bancarias(id),
  status           text NOT NULL DEFAULT 'separando' CHECK (status IN ('separando', 'pronta', 'em_rota', 'concluida', 'cancelada')),
  observacao       text NOT NULL DEFAULT '',
  separada_em      timestamptz,
  separada_por     uuid,
  conferida_papel  boolean NOT NULL DEFAULT false,
  saiu_em          timestamptz,
  concluida_em     timestamptz,
  cancelada_em     timestamptz,
  criada_por       uuid,
  criada_por_nome  text NOT NULL DEFAULT '',
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, loja_id, numero)
);
CREATE INDEX entregas_lista ON entregas (tenant_id, loja_id, created_at DESC);
CREATE INDEX entregas_entregador ON entregas (tenant_id, entregador_id, status);
ALTER TABLE entregas ENABLE ROW LEVEL SECURITY;
ALTER TABLE entregas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON entregas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE entrega_paradas (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id            uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  entrega_id           uuid NOT NULL REFERENCES entregas(id) ON DELETE CASCADE,
  pedido_id            uuid NOT NULL REFERENCES pedidos(id),
  ordem                int NOT NULL,
  status               text NOT NULL DEFAULT 'pendente' CHECK (status IN ('pendente', 'chegou', 'entregue', 'nao_entregue', 'adiada')),
  a_receber            numeric(14,2) NOT NULL DEFAULT 0 CHECK (a_receber >= 0),
  chegou_em            timestamptz,
  concluida_em         timestamptz,
  recebeu_nome         text NOT NULL DEFAULT '',
  motivo               text NOT NULL DEFAULT '',
  depois               text NOT NULL DEFAULT '' CHECK (depois IN ('', 'tentar_hoje', 'voltar')),
  forma_recebimento    text NOT NULL DEFAULT '' CHECK (forma_recebimento IN ('', 'dinheiro', 'pix', 'cartao', 'nao_recebi')),
  valor_recebido       numeric(14,2) NOT NULL DEFAULT 0 CHECK (valor_recebido >= 0),
  lat                  double precision,
  lng                  double precision,
  precisao_m           double precision,
  distancia_m          double precision,
  baixas               jsonb NOT NULL DEFAULT '[]',
  situacao_ok          boolean NOT NULL DEFAULT true,
  situacao_anterior_id uuid REFERENCES situacoes_pedido(id),
  pendencia            text NOT NULL DEFAULT '',
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  UNIQUE (entrega_id, pedido_id)
);
CREATE INDEX entrega_paradas_entrega ON entrega_paradas (entrega_id, ordem);
CREATE INDEX entrega_paradas_pedido ON entrega_paradas (tenant_id, pedido_id);
ALTER TABLE entrega_paradas ENABLE ROW LEVEL SECURITY;
ALTER TABLE entrega_paradas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON entrega_paradas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- A foto e o traço da assinatura ficam à parte: a lista de paradas nunca carrega imagem.
CREATE TABLE entrega_provas (
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  parada_id       uuid NOT NULL REFERENCES entrega_paradas(id) ON DELETE CASCADE,
  foto            bytea,
  foto_tipo       text NOT NULL DEFAULT 'image/jpeg',
  assinatura      bytea,
  colhida_em      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (parada_id)
);
ALTER TABLE entrega_provas ENABLE ROW LEVEL SECURITY;
ALTER TABLE entrega_provas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON entrega_provas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Separação item a item: uma linha por linha do pedido de cada parada. «quantidade» é a do pedido naquele momento; «separado» é o que foi para o carro.
CREATE TABLE entrega_separacao_itens (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  entrega_id    uuid NOT NULL REFERENCES entregas(id) ON DELETE CASCADE,
  parada_id     uuid NOT NULL REFERENCES entrega_paradas(id) ON DELETE CASCADE,
  pedido_id     uuid NOT NULL REFERENCES pedidos(id),
  linha         int NOT NULL,
  item_id       uuid NOT NULL REFERENCES itens(id),
  nome          text NOT NULL DEFAULT '',
  variacao      text NOT NULL DEFAULT '',
  codigo_barras text NOT NULL DEFAULT '',
  unidade       text NOT NULL DEFAULT '',
  quantidade    numeric(14,3) NOT NULL CHECK (quantidade > 0),
  separado      numeric(14,3) NOT NULL DEFAULT 0 CHECK (separado >= 0),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (parada_id, linha)
);
CREATE INDEX entrega_separacao_entrega ON entrega_separacao_itens (entrega_id);
ALTER TABLE entrega_separacao_itens ENABLE ROW LEVEL SECURITY;
ALTER TABLE entrega_separacao_itens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON entrega_separacao_itens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- O ponto da porta do cliente, guardado na última entrega feita, para o mapa da próxima.
CREATE TABLE entrega_portas (
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  pessoa_id     uuid NOT NULL REFERENCES pessoas(id) ON DELETE CASCADE,
  lat           double precision NOT NULL,
  lng           double precision NOT NULL,
  atualizado_em timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (pessoa_id)
);
ALTER TABLE entrega_portas ENABLE ROW LEVEL SECURITY;
ALTER TABLE entrega_portas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON entrega_portas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE entrega_portas;
DROP TABLE entrega_separacao_itens;
DROP TABLE entrega_provas;
DROP TABLE entrega_paradas;
DROP TABLE entregas;
