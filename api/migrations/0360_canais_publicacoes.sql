-- CV-08: publicação de anúncio no canal a partir do produto do Nitrous. A linha nasce «pendente» ANTES de qualquer chamada ao canal e
-- guarda o que já foi feito (fotos enviadas, hora da tentativa de criar o anúncio, id do anúncio criado). É isso que impede o anúncio
-- duplicado quando a resposta do canal se perde: a nova tentativa procura o anúncio no canal antes de criar outro.
-- +goose Up
CREATE TABLE mkt_publicacoes (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id       uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  item_id        uuid NOT NULL REFERENCES itens(id),
  chave          text NOT NULL,
  estado         text NOT NULL DEFAULT 'pendente' CHECK (estado IN ('pendente', 'enviando', 'publicada', 'falhou')),
  titulo         text NOT NULL,
  categoria_id   text NOT NULL,
  pedido         jsonb NOT NULL DEFAULT '{}',
  fotos_canal    jsonb NOT NULL DEFAULT '{}',
  postado_em     timestamptz,
  ext_id         text NOT NULL DEFAULT '',
  permalink      text NOT NULL DEFAULT '',
  anuncio_id     uuid,
  erro           text NOT NULL DEFAULT '',
  erros          jsonb NOT NULL DEFAULT '{}',
  tentativas     int NOT NULL DEFAULT 0,
  criado_por     uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (conta_id, chave)
);
CREATE INDEX mkt_publicacoes_item ON mkt_publicacoes (tenant_id, item_id, created_at DESC);
CREATE INDEX mkt_publicacoes_conta ON mkt_publicacoes (tenant_id, conta_id, created_at DESC);
ALTER TABLE mkt_publicacoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_publicacoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_publicacoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mkt_publicacoes;
