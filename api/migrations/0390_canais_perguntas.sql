-- O título e o endereço do anúncio vêm do espelho (mkt_anuncios) na hora de ler, ligado por conta e id externo.
-- CV-09: perguntas dos compradores nos anúncios (pré-venda). Uma linha por pergunta do canal (conta + id externo): a importação pelo
-- aviso e pela consulta de reserva é idempotente. A resposta publicada no anúncio fica aqui também. docs/modulos/canais-venda.md §4.
-- +goose Up
CREATE TABLE mkt_perguntas (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id         uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  ext_id           text NOT NULL CHECK (char_length(ext_id) BETWEEN 1 AND 100),
  ext_anuncio_id   text NOT NULL DEFAULT '',
  comprador_ext_id text NOT NULL DEFAULT '',
  comprador        text NOT NULL DEFAULT '',
  texto            text NOT NULL DEFAULT '',
  estado           text NOT NULL DEFAULT 'sem_resposta' CHECK (estado IN ('sem_resposta', 'respondida', 'encerrada')),
  resposta         text NOT NULL DEFAULT '',
  respondida_em    timestamptz,
  respondida_por   uuid REFERENCES users(id),
  respondendo_ate  timestamptz,
  criada_canal_em  timestamptz NOT NULL DEFAULT now(),
  prazo_resposta   timestamptz,
  importada_em     timestamptz NOT NULL DEFAULT now(),
  atualizada_em    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (conta_id, ext_id)
);
CREATE INDEX mkt_perguntas_fila ON mkt_perguntas (tenant_id, estado, criada_canal_em DESC);
CREATE INDEX mkt_perguntas_conta ON mkt_perguntas (tenant_id, conta_id, criada_canal_em DESC);
CREATE INDEX mkt_perguntas_anuncio ON mkt_perguntas (tenant_id, conta_id, ext_anuncio_id);
ALTER TABLE mkt_perguntas ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_perguntas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_perguntas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mkt_perguntas;
