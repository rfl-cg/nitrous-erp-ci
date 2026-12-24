-- CF-13: avisos por e-mail. Cada empresa liga os que quiser (contas a pagar e a receber vencendo, estoque abaixo do
-- mínimo, certificado A1 vencendo), escolhe os destinatários (usuários) e a antecedência em dias.

-- +goose Up
CREATE TABLE avisos_email (
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  tipo          text NOT NULL CHECK (tipo IN ('pagar', 'receber', 'estoque', 'certificado')),
  ativo         boolean NOT NULL DEFAULT false,
  antecedencia  integer NOT NULL DEFAULT 7 CHECK (antecedencia BETWEEN 0 AND 365),
  PRIMARY KEY (tenant_id, tipo)
);

CREATE TABLE aviso_destinatarios (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  tipo       text NOT NULL,
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (tenant_id, tipo, user_id),
  FOREIGN KEY (tenant_id, tipo) REFERENCES avisos_email (tenant_id, tipo) ON DELETE CASCADE
);

-- Registro do que já foi avisado: o mesmo item não vai duas vezes ao mesmo usuário no mesmo dia.
CREATE TABLE aviso_envios (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  tipo       text NOT NULL,
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  item       text NOT NULL,
  dia        date NOT NULL DEFAULT current_date,
  PRIMARY KEY (tenant_id, tipo, user_id, item, dia)
);
CREATE INDEX aviso_envios_dia_idx ON aviso_envios (dia);

ALTER TABLE avisos_email ENABLE ROW LEVEL SECURITY;
ALTER TABLE aviso_destinatarios ENABLE ROW LEVEL SECURITY;
ALTER TABLE aviso_envios ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON avisos_email USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE POLICY tenant_isolation ON aviso_destinatarios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE POLICY tenant_isolation ON aviso_envios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON avisos_email, aviso_destinatarios, aviso_envios TO nitrous_app;

-- A rotina diária não tem empresa de partida: o papel nitrous_sys só descobre quais têm algum aviso ligado.
-- Todo o resto é lido depois, sob RLS, no contexto da empresa.
GRANT SELECT (tenant_id, ativo) ON avisos_email TO nitrous_sys;
CREATE POLICY sys_listar ON avisos_email FOR SELECT TO nitrous_sys USING (ativo);

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE aviso_envios, aviso_destinatarios, avisos_email;
