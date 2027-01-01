-- CV-01: caixa de entrada dos avisos do canal e fila de trabalho (envios e buscas) com tentativas e espera crescente.
-- +goose Up
-- O receptor público só grava aqui (nada de processar): o corpo bruto fica guardado, nunca é confiado, e o trabalhador
-- busca o recurso de novo no canal com o token da conta. O corpo só serve até o aviso ser tratado: depois é esvaziado.
CREATE TABLE mkt_avisos (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id       uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  canal          text NOT NULL,
  ext_conta_id   text NOT NULL,
  topico         text NOT NULL,
  recurso        text NOT NULL DEFAULT '',
  chave_dedupe   text NOT NULL,
  corpo          bytea NOT NULL DEFAULT '',
  recebido_em    timestamptz NOT NULL DEFAULT now(),
  estado         text NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente', 'reservado', 'feito', 'falhou')),
  tentativas     int NOT NULL DEFAULT 0,
  proxima_em     timestamptz NOT NULL DEFAULT now(),
  reservado_ate  timestamptz,
  processado_em  timestamptz,
  erro           text NOT NULL DEFAULT '',
  UNIQUE (conta_id, chave_dedupe) -- por conta: o id de notificação de um vendedor não pode bloquear o de outro
);
-- Vários avisos do mesmo recurso ainda pendentes viram um só (o aviso só diz «mudou»; o trabalhador busca o estado atual).
CREATE UNIQUE INDEX mkt_avisos_pendente_uq ON mkt_avisos (conta_id, topico, recurso) WHERE estado = 'pendente';
CREATE INDEX mkt_avisos_fila ON mkt_avisos (proxima_em) WHERE estado IN ('pendente', 'reservado');
CREATE INDEX mkt_avisos_conta ON mkt_avisos (tenant_id, conta_id, recebido_em DESC);
ALTER TABLE mkt_avisos ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_avisos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_avisos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- A chave de idempotência junta os pedidos iguais ainda pendentes (vários eventos de estoque do mesmo anúncio viram um job).
CREATE TABLE mkt_jobs (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id           uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  tipo               text NOT NULL,
  alvo               text NOT NULL DEFAULT '',
  chave_idempotencia text NOT NULL,
  payload            jsonb NOT NULL DEFAULT '{}',
  estado             text NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente', 'reservado', 'feito', 'falhou')),
  tentativas         int NOT NULL DEFAULT 0,
  proxima_em         timestamptz NOT NULL DEFAULT now(),
  reservado_ate      timestamptz,
  erro_publico       text NOT NULL DEFAULT '',
  erro_tecnico       text NOT NULL DEFAULT '',
  criado_em          timestamptz NOT NULL DEFAULT now(),
  concluido_em       timestamptz
);
CREATE UNIQUE INDEX mkt_jobs_pendente_uq ON mkt_jobs (conta_id, chave_idempotencia) WHERE estado = 'pendente';
CREATE INDEX mkt_jobs_fila ON mkt_jobs (proxima_em) WHERE estado IN ('pendente', 'reservado');
CREATE INDEX mkt_jobs_conta ON mkt_jobs (tenant_id, conta_id, criado_em DESC);
ALTER TABLE mkt_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_jobs USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mkt_jobs;
DROP TABLE mkt_avisos;
