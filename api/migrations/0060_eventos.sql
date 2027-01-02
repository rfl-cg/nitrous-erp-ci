-- +goose Up
-- W-01: base de eventos (outbox). O evento é gravado na MESMA transação da mudança de negócio (platform/eventos.Publicar):
-- sem commit, sem evento. Um despachante em segundo plano (nitrous_sys, entre empresas) distribui cada evento aos
-- consumidores (W-02 sino, W-03 webhooks, CF-13 e-mails) e guarda o estado de cada entrega em evento_entregas.

CREATE TABLE eventos (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  seq            bigint GENERATED ALWAYS AS IDENTITY,          -- ordem de leitura e de entrega (por agregado)
  tipo           text NOT NULL,                                -- ex.: venda.criada
  versao         int NOT NULL DEFAULT 1,                       -- versão do formato da carga
  agregado       text NOT NULL,                                -- ex.: pedido, nota_fiscal, lancamento
  agregado_id    uuid NOT NULL,
  loja_id        uuid,
  ator_tipo      text,
  ator_id        uuid,
  ator_nome      text,
  canal          text NOT NULL,
  carga          jsonb NOT NULL DEFAULT '{}'::jsonb,
  ocorrido_em    timestamptz NOT NULL DEFAULT now(),
  distribuido_em timestamptz                                   -- quando o despachante criou as entregas
);
CREATE INDEX eventos_leitura ON eventos (tenant_id, seq DESC);
CREATE INDEX eventos_agregado ON eventos (tenant_id, agregado, agregado_id, seq);
CREATE INDEX eventos_a_distribuir ON eventos (seq) WHERE distribuido_em IS NULL;
CREATE INDEX eventos_expurgo ON eventos (ocorrido_em);

CREATE TABLE evento_entregas (
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  evento_id     uuid NOT NULL REFERENCES eventos(id) ON DELETE CASCADE,
  consumidor    text NOT NULL,
  seq           bigint NOT NULL,                               -- cópia de eventos.seq/agregado: a ordem por agregado sem join
  agregado      text NOT NULL,
  agregado_id   uuid NOT NULL,
  estado        text NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente','em_andamento','entregue','falhou')),
  tentativas    int NOT NULL DEFAULT 0,
  proxima_em    timestamptz NOT NULL DEFAULT now(),
  reservado_ate timestamptz,                                   -- reserva (lease) do despachante que está entregando
  ultimo_erro   text,
  entregue_em   timestamptz,
  PRIMARY KEY (evento_id, consumidor)
);
CREATE INDEX evento_entregas_fila ON evento_entregas (seq) WHERE estado IN ('pendente','em_andamento');
CREATE INDEX evento_entregas_ordem ON evento_entregas (consumidor, tenant_id, agregado, agregado_id, seq) WHERE estado IN ('pendente','em_andamento');
CREATE INDEX evento_entregas_expurgo ON evento_entregas (tenant_id, consumidor, estado);

ALTER TABLE eventos ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON eventos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE evento_entregas ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON evento_entregas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- O evento é um fato: a aplicação só grava e lê (quem muda o estado das entregas é o despachante, como nitrous_sys).
REVOKE UPDATE, DELETE ON eventos FROM nitrous_app;
REVOKE INSERT, UPDATE, DELETE ON evento_entregas FROM nitrous_app;

-- Despachante (nitrous_sys): lê e marca a distribuição dos eventos, cria e atualiza as entregas, expurga os antigos.
GRANT SELECT ON eventos, evento_entregas TO nitrous_sys;
GRANT UPDATE (distribuido_em) ON eventos TO nitrous_sys;
GRANT DELETE ON eventos, evento_entregas TO nitrous_sys;
GRANT INSERT ON evento_entregas TO nitrous_sys;
GRANT UPDATE (estado, tentativas, proxima_em, reservado_ate, ultimo_erro, entregue_em) ON evento_entregas TO nitrous_sys;

CREATE POLICY sys_ler ON eventos FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_distribuir ON eventos FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);
CREATE POLICY sys_expurgar ON eventos FOR DELETE TO nitrous_sys USING (true);
CREATE POLICY sys_ler ON evento_entregas FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON evento_entregas FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE POLICY sys_atualizar ON evento_entregas FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);
CREATE POLICY sys_expurgar ON evento_entregas FOR DELETE TO nitrous_sys USING (true);

-- +goose Down
DROP TABLE evento_entregas, eventos;
