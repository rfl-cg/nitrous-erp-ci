-- ASS-01: lembrete automático da e-Assinatura. Uma linha por empresa: desligado por padrão; depois de `dias` dias sem aceite do
-- documento enviado para assinatura, a rotina diária (platform/eventos/tempo.go) publica «assinatura.lembrete» e o consumidor
-- reenvia o link, no máximo `maximo` lembretes por documento.

-- +goose Up
CREATE TABLE assinatura_lembretes (
  tenant_id     uuid PRIMARY KEY REFERENCES tenants(id),
  ativo         boolean NOT NULL DEFAULT false,
  dias          integer NOT NULL DEFAULT 3 CHECK (dias BETWEEN 1 AND 60),
  maximo        integer NOT NULL DEFAULT 2 CHECK (maximo BETWEEN 1 AND 5),
  atualizado_em timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE assinatura_lembretes ENABLE ROW LEVEL SECURITY;
ALTER TABLE assinatura_lembretes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON assinatura_lembretes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON assinatura_lembretes TO nitrous_app;

-- Um envio de link de assinatura por documento e por dia. É o que garante «uma vez por dia» (a linha é reservada antes de enviar e
-- apagada se o envio falha) e o que a rotina do lembrete lê: último dia e quantidade de envios. A auditoria (audit_log) só registra.
CREATE TABLE assinatura_envios (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  pedido_id  uuid NOT NULL REFERENCES pedidos(id),
  dia        date NOT NULL,
  enviado_em timestamptz NOT NULL DEFAULT now(),
  canal      text NOT NULL DEFAULT 'email' CHECK (canal IN ('email', 'whatsapp')),
  lembrete   boolean NOT NULL DEFAULT false,
  ator_nome  text NOT NULL DEFAULT '',
  PRIMARY KEY (tenant_id, pedido_id, dia)
);
ALTER TABLE assinatura_envios ENABLE ROW LEVEL SECURITY;
ALTER TABLE assinatura_envios FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON assinatura_envios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON assinatura_envios TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE assinatura_envios;
DROP TABLE assinatura_lembretes;
