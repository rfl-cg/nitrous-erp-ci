-- +goose Up
CREATE TABLE mk_envios (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  campanha_id uuid NOT NULL REFERENCES mk_campanhas(id),
  cliente_id uuid REFERENCES pessoas(id) ON DELETE SET NULL,
  email text NOT NULL,
  situacao text NOT NULL DEFAULT 'fila' CHECK (situacao IN ('fila','processando','enviado','entregue','devolvido','recusado','erro')),
  provedor_msg_id text,
  aberto_em timestamptz,
  clicado_em timestamptz,
  descadastrado_em timestamptz,
  spam_em timestamptz,
  enviado_em timestamptz,
  tentar_em timestamptz NOT NULL DEFAULT now(),
  tentativas integer NOT NULL DEFAULT 0,
  ultimo_erro text NOT NULL DEFAULT '',
  UNIQUE (campanha_id,email)
);
CREATE INDEX mk_envios_fila ON mk_envios (tenant_id,campanha_id,situacao,tentar_em);
CREATE INDEX mk_envios_provedor ON mk_envios (provedor_msg_id) WHERE provedor_msg_id IS NOT NULL;
ALTER TABLE mk_envios ENABLE ROW LEVEL SECURITY;
ALTER TABLE mk_envios FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mk_envios USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());

GRANT SELECT (tenant_id,id,situacao,agendada_para,iniciada_em) ON mk_campanhas TO nitrous_sys;
CREATE POLICY sys_mk_fila ON mk_campanhas FOR SELECT TO nitrous_sys USING (situacao IN ('agendada','enviando'));
GRANT SELECT (tenant_id,id,provedor_msg_id,email) ON mk_envios TO nitrous_sys;
CREATE POLICY sys_mk_correlacao ON mk_envios FOR SELECT TO nitrous_sys USING (true);

ALTER TABLE mk_campanhas ADD COLUMN lojas_publico uuid[], ADD COLUMN publico_restrito boolean NOT NULL DEFAULT false;

-- A conta do provedor é compartilhada. Somente o papel de sistema acessa a cota.
CREATE TABLE mk_cota_diaria (
  dia date PRIMARY KEY,
  enviados_promocao integer NOT NULL DEFAULT 0,
  enviados_sistema integer NOT NULL DEFAULT 0,
  ultima_empresa uuid
);
REVOKE ALL ON mk_cota_diaria FROM nitrous_app;
GRANT SELECT,INSERT,UPDATE ON mk_cota_diaria TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mk_cota_diaria, mk_envios;
ALTER TABLE mk_campanhas DROP COLUMN lojas_publico, DROP COLUMN publico_restrito;
DROP POLICY sys_mk_fila ON mk_campanhas;
REVOKE SELECT (tenant_id,id,situacao,agendada_para,iniciada_em) ON mk_campanhas FROM nitrous_sys;
