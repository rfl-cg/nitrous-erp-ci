-- CV-09: mensagens pós-venda. Uma linha por mensagem do canal (conta + id externo); a conversa é o pacote (ext_pack_id). O vínculo com o
-- pedido do canal é feito pelo pacote, na hora de ler, para valer mesmo quando o pedido chega depois da mensagem.
-- +goose Up
CREATE TABLE mkt_mensagens (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id     uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  ext_id       text NOT NULL CHECK (char_length(ext_id) BETWEEN 1 AND 100),
  ext_pack_id  text NOT NULL CHECK (char_length(ext_pack_id) BETWEEN 1 AND 100),
  comprador_ext_id text NOT NULL DEFAULT '',
  comprador    text NOT NULL DEFAULT '',
  sentido      text NOT NULL CHECK (sentido IN ('recebida', 'enviada')),
  texto        text NOT NULL DEFAULT '',
  em           timestamptz NOT NULL DEFAULT now(),
  lida_em      timestamptz,
  enviada_por  uuid REFERENCES users(id),
  importada_em timestamptz NOT NULL DEFAULT now(),
  UNIQUE (conta_id, ext_id)
);
CREATE INDEX mkt_mensagens_pacote ON mkt_mensagens (tenant_id, conta_id, ext_pack_id, em DESC);
CREATE INDEX mkt_mensagens_nao_lidas ON mkt_mensagens (tenant_id, conta_id) WHERE sentido = 'recebida' AND lida_em IS NULL;
ALTER TABLE mkt_mensagens ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_mensagens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_mensagens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mkt_mensagens;
