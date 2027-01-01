-- +goose Up
-- YT-04, revisão de segurança: o bloqueio por código errado fica no banco (sobrevive a deploy e a mais de uma instância) e o estado
-- que torna o desafio da entrada e a prova do OAuth de uso único. usuario_2fa_falhas guarda cada erro; usuario_2fa_estado guarda
-- o bloqueio (temporário ou até redefinir), (um acerto marca os erros como fora da «janela curta» sem apagá-los) e os últimos desafio e prova usados.
CREATE TABLE usuario_2fa_estado (
  tenant_id         uuid NOT NULL REFERENCES tenants(id),
  user_id           uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  bloqueado_ate     timestamptz,
  travado           boolean NOT NULL DEFAULT false,
  ultimo_desafio_ms bigint NOT NULL DEFAULT 0,
  ultima_prova_ms   bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id)
);
CREATE INDEX ON usuario_2fa_estado (tenant_id);

CREATE TABLE usuario_2fa_falhas (
  id        uuid PRIMARY KEY,
  tenant_id uuid NOT NULL REFERENCES tenants(id),
  user_id   uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  em        timestamptz NOT NULL,
  curta     boolean NOT NULL DEFAULT true -- na «janela curta» (desde o último acerto); um acerto zera só isto
);
CREATE INDEX ON usuario_2fa_falhas (user_id, em);
CREATE INDEX ON usuario_2fa_falhas (tenant_id);

ALTER TABLE usuario_2fa_estado ENABLE ROW LEVEL SECURITY;
ALTER TABLE usuario_2fa_falhas ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON usuario_2fa_estado USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE POLICY tenant_isolation ON usuario_2fa_falhas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

GRANT SELECT, INSERT, UPDATE, DELETE ON usuario_2fa_estado, usuario_2fa_falhas TO nitrous_app;

SELECT app_fk_tenant();

GRANT SELECT, INSERT, UPDATE ON usuario_2fa_estado TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE (curta) ON usuario_2fa_falhas TO nitrous_sys;
CREATE POLICY sys_ler ON usuario_2fa_estado FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON usuario_2fa_estado FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE POLICY sys_atualizar ON usuario_2fa_estado FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);
CREATE POLICY sys_ler ON usuario_2fa_falhas FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON usuario_2fa_falhas FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE POLICY sys_atualizar ON usuario_2fa_falhas FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);

-- +goose Down
DROP TABLE usuario_2fa_falhas;
DROP TABLE usuario_2fa_estado;
