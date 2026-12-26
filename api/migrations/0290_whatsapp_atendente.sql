-- +goose Up
-- WA-02: o time conversa com o Assistente do ERP pelo WhatsApp (número da plataforma, WA-01).
-- ia_config.whatsapp_ligado: a chave da empresa (desligada por padrão); usuario_celular.atendente_em: o aceite de cada pessoa.
-- whatsapp_turnos: um registro por mensagem tratada. Serve a três coisas: deduplicar (a Evolution reenvia o mesmo webhook), saber qual conversa
-- do Assistente é a do WhatsApp (só proposta feita ali se confirma ali com SIM) e auditar cada vez que o time falou com o ERP.
-- Não guarda o texto das mensagens (o histórico da conversa já fica em ia_mensagens) nem o número (só o id da mensagem do WhatsApp).
ALTER TABLE ia_config ADD COLUMN whatsapp_ligado boolean NOT NULL DEFAULT false;
ALTER TABLE usuario_celular ADD COLUMN atendente_em timestamptz;

CREATE TABLE whatsapp_turnos (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  mensagem_id text NOT NULL CHECK (length(mensagem_id) BETWEEN 1 AND 200),
  conversa_id uuid REFERENCES ia_conversas(id) ON DELETE SET NULL,
  tipo        text NOT NULL CHECK (tipo IN ('consulta', 'confirmacao', 'cancelamento', 'recusa', 'teto', 'erro')),
  criado_em   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, mensagem_id)
);
CREATE INDEX ON whatsapp_turnos (tenant_id, user_id, criado_em DESC);
CREATE INDEX ON whatsapp_turnos (conversa_id);
ALTER TABLE whatsapp_turnos ENABLE ROW LEVEL SECURITY;
ALTER TABLE whatsapp_turnos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON whatsapp_turnos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE ON whatsapp_turnos TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE whatsapp_turnos;
ALTER TABLE usuario_celular DROP COLUMN atendente_em;
ALTER TABLE ia_config DROP COLUMN whatsapp_ligado;
