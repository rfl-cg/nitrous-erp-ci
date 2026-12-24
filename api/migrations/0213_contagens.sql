-- LX-08: contagem de estoque (inventário) por leitor. Uma contagem é uma sessão por loja (e área), com vários contadores. Quem conta
-- não vê o saldo do sistema (contagem cega): só as leituras (produto, quantidade, hora do bip) são guardadas; a proposta de ajuste
-- (saldo no bip, vendas no meio, diferença em unidades e em R$) é calculada no servidor, para o gerente, e só ao fechar vira movimento
-- de estoque (estoque/movimento.Aplicar, origem «contagem»). Leitura enviada sem sinal repete com a mesma chave sem duplicar.
-- +goose Up
CREATE TABLE contagens (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  loja_id          uuid NOT NULL REFERENCES lojas(id),
  numero           bigint NOT NULL,
  nome             text NOT NULL CHECK (length(btrim(nome)) BETWEEN 1 AND 80),
  area             text NOT NULL DEFAULT '' CHECK (length(area) <= 80),
  observacao       text NOT NULL DEFAULT '' CHECK (length(observacao) <= 500),
  status           text NOT NULL DEFAULT 'aberta' CHECK (status IN ('aberta', 'fechada', 'desfeita', 'cancelada')),
  iniciada_em      timestamptz NOT NULL DEFAULT clock_timestamp(),
  criada_por       uuid,
  criada_por_nome  text NOT NULL DEFAULT '',
  fechada_em       timestamptz,
  fechada_por      uuid,
  fechada_por_nome text NOT NULL DEFAULT '',
  desfeita_em      timestamptz,
  desfeita_por     uuid,
  desfeita_por_nome text NOT NULL DEFAULT '',
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (loja_id, numero)
);
CREATE INDEX contagens_lista ON contagens (tenant_id, loja_id, iniciada_em DESC);
ALTER TABLE contagens ENABLE ROW LEVEL SECURITY;
ALTER TABLE contagens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contagens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Cada bip com a quantidade contada. `chave` (a mesma Idempotency-Key da fila do aparelho) impede duplicar ao repetir o envio.
-- `lida_em` é a hora do bip já corrigida pelo relógio do servidor; `modo` somar acrescenta, substituir troca o que a mesma pessoa já contou do produto.
CREATE TABLE contagem_leituras (
  id            uuid PRIMARY KEY,
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  contagem_id   uuid NOT NULL REFERENCES contagens(id),
  item_id       uuid NOT NULL REFERENCES itens(id),
  quantidade    numeric(14,3) NOT NULL CHECK (quantidade >= 0),
  modo          text NOT NULL DEFAULT 'somar' CHECK (modo IN ('somar', 'substituir')),
  lida_em       timestamptz NOT NULL,
  recebida_em   timestamptz NOT NULL DEFAULT clock_timestamp(),
  contador_id   uuid,
  contador_nome text NOT NULL DEFAULT '',
  chave         text NOT NULL CHECK (length(chave) BETWEEN 1 AND 80),
  UNIQUE (contagem_id, chave)
);
CREATE INDEX contagem_leituras_item ON contagem_leituras (contagem_id, item_id, lida_em);
ALTER TABLE contagem_leituras ENABLE ROW LEVEL SECURITY;
ALTER TABLE contagem_leituras FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contagem_leituras USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- O que a gerência decide por produto (recontar, aprovar a diferença grande) e, ao fechar, o que foi lançado.
CREATE TABLE contagem_itens (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  contagem_id      uuid NOT NULL REFERENCES contagens(id),
  item_id          uuid NOT NULL REFERENCES itens(id),
  recontar_desde   timestamptz,
  aprovado_em      timestamptz,
  aprovado_por     uuid,
  aprovado_por_nome text NOT NULL DEFAULT '',
  aprovado_contado numeric(14,3),
  lancado          boolean NOT NULL DEFAULT false,
  saldo_bip        numeric(14,3),
  vendido_meio     numeric(14,3),
  contado          numeric(14,3),
  ajuste           numeric(14,3),
  custo_unit       numeric(14,4),
  UNIQUE (contagem_id, item_id)
);
ALTER TABLE contagem_itens ENABLE ROW LEVEL SECURITY;
ALTER TABLE contagem_itens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contagem_itens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE contagem_itens;
DROP TABLE contagem_leituras;
DROP TABLE contagens;
