-- +goose Up
-- FID-01: pontos de fidelidade. Um livro-razão imutável por cliente (ganho, resgate, estorno, expiração); o saldo é a soma do livro.
-- O resgate vira vale-compra pelo mesmo serviço de vales (origem «fidelidade»): não existe um segundo tipo de crédito.
-- Decisão fora da referência (regra 4): começa desligado; 1 ponto por R$ 1, 100 pontos = vale de R$ 5, validade de 12 meses.
CREATE TABLE fidelidade_config (
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id         uuid NOT NULL REFERENCES lojas(id),
  ativo           boolean NOT NULL DEFAULT false,
  pontos_por_real numeric(10,2) NOT NULL DEFAULT 1 CHECK (pontos_por_real > 0 AND pontos_por_real <= 1000),
  pontos_resgate  integer NOT NULL DEFAULT 100 CHECK (pontos_resgate > 0),
  valor_resgate   numeric(14,2) NOT NULL DEFAULT 5 CHECK (valor_resgate > 0),
  validade_meses  integer NOT NULL DEFAULT 12 CHECK (validade_meses BETWEEN 0 AND 120),
  avisar_dias     integer NOT NULL DEFAULT 30 CHECK (avisar_dias BETWEEN 0 AND 365),
  -- quando o programa foi ligado pela última vez (desligado->ligado grava agora; desligar mantém; ligar de novo grava de novo).
  -- Só a venda com data a partir desse dia (em Brasília) rende pontos, inclusive a venda antiga reeditada depois (decisão do orquestrador, 17/12/2026).
  ativo_desde     timestamptz,
  updated_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, loja_id)
);
ALTER TABLE fidelidade_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE fidelidade_config FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fidelidade_config USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE fidelidade_movimentos (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id       uuid NOT NULL REFERENCES lojas(id),
  cliente_id    uuid NOT NULL REFERENCES pessoas(id),
  tipo          text NOT NULL CHECK (tipo IN ('ganho','resgate','estorno','expiracao')),
  -- venda: pontos da venda; ajuste: venda editada; resgate_cancelado: pontos que voltam com o cancelamento do vale
  motivo        text NOT NULL CHECK (motivo IN ('venda','ajuste','resgate_cancelado','resgate','devolucao','cancelamento','expiracao')),
  pontos        integer NOT NULL,
  base_valor    numeric(14,2),
  expira_em     date,
  pedido_id     uuid REFERENCES pedidos(id),
  ciclo         integer,   -- 1 na primeira vez que a venda rende pontos; +1 a cada reativação depois de cancelada
  devolucao_id  uuid REFERENCES devolucoes(id),
  vale_id       uuid REFERENCES vales_compra(id),
  ganho_id      uuid REFERENCES fidelidade_movimentos(id), -- o lote de pontos de onde o estorno saiu (a expiração desconta do lote certo)
  dia           date,
  observacao    text,
  ator_nome     text,
  created_at    timestamptz NOT NULL DEFAULT now(),
  CHECK ((tipo = 'ganho' AND pontos > 0 AND motivo IN ('venda','ajuste','resgate_cancelado'))
      OR (tipo = 'resgate' AND pontos < 0 AND motivo = 'resgate')
      OR (tipo = 'estorno' AND pontos <= 0 AND motivo IN ('devolucao','cancelamento','ajuste'))
      OR (tipo = 'expiracao' AND pontos < 0 AND motivo = 'expiracao')),
  CHECK (tipo = 'ganho' OR expira_em IS NULL),
  CHECK (tipo <> 'expiracao' OR dia IS NOT NULL),
  CHECK (motivo NOT IN ('venda','ajuste','devolucao','cancelamento') OR (pedido_id IS NOT NULL AND ciclo IS NOT NULL))
);
CREATE INDEX fidelidade_movimentos_cliente ON fidelidade_movimentos (tenant_id, cliente_id, created_at DESC, id);
CREATE INDEX fidelidade_movimentos_pedido ON fidelidade_movimentos (tenant_id, pedido_id) WHERE pedido_id IS NOT NULL;
-- índices das FKs compostas (tenant_id, coluna): sem filtro, ou só IS NOT NULL (guarda TestArquiteturaFKCompostaTemIndice)
CREATE INDEX fidelidade_movimentos_loja ON fidelidade_movimentos (tenant_id, loja_id);
CREATE INDEX fidelidade_movimentos_devolucao ON fidelidade_movimentos (tenant_id, devolucao_id) WHERE devolucao_id IS NOT NULL;
CREATE INDEX fidelidade_movimentos_vale ON fidelidade_movimentos (tenant_id, vale_id) WHERE vale_id IS NOT NULL;
CREATE INDEX fidelidade_movimentos_ganho ON fidelidade_movimentos (tenant_id, ganho_id) WHERE ganho_id IS NOT NULL;
-- a rotina diária procura os lotes que vencem
CREATE INDEX fidelidade_ganhos_vencimento ON fidelidade_movimentos (tenant_id, cliente_id, expira_em) WHERE tipo = 'ganho' AND expira_em IS NOT NULL;
-- um ganho de venda por ciclo e um cancelamento por ciclo: duas gravações ao mesmo tempo não duplicam pontos
CREATE UNIQUE INDEX fidelidade_ganho_venda_uq ON fidelidade_movimentos (tenant_id, pedido_id, ciclo) WHERE tipo = 'ganho' AND motivo = 'venda';
CREATE UNIQUE INDEX fidelidade_cancelamento_uq ON fidelidade_movimentos (tenant_id, pedido_id, ciclo) WHERE motivo = 'cancelamento';
-- um estorno por devolução, uma volta de resgate por vale e uma expiração por cliente e dia: repetir não repete o efeito
CREATE UNIQUE INDEX fidelidade_estorno_devolucao_uq ON fidelidade_movimentos (tenant_id, devolucao_id) WHERE motivo = 'devolucao';
CREATE UNIQUE INDEX fidelidade_resgate_cancelado_uq ON fidelidade_movimentos (tenant_id, vale_id) WHERE motivo = 'resgate_cancelado';
CREATE UNIQUE INDEX fidelidade_expiracao_dia_uq ON fidelidade_movimentos (tenant_id, cliente_id, dia) WHERE tipo = 'expiracao';
ALTER TABLE fidelidade_movimentos ENABLE ROW LEVEL SECURITY;
ALTER TABLE fidelidade_movimentos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fidelidade_movimentos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
-- livro imutável: só acrescenta
REVOKE UPDATE, DELETE, TRUNCATE ON fidelidade_movimentos FROM nitrous_app;

ALTER TABLE vales_compra DROP CONSTRAINT vales_compra_origem_check;
ALTER TABLE vales_compra ADD CONSTRAINT vales_compra_origem_check CHECK (origem IN ('avulso','devolucao','fidelidade'));

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE vales_compra DROP CONSTRAINT vales_compra_origem_check;
ALTER TABLE vales_compra ADD CONSTRAINT vales_compra_origem_check CHECK (origem IN ('avulso','devolucao'));
DROP TABLE fidelidade_movimentos, fidelidade_config;
