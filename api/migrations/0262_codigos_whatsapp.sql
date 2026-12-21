-- +goose Up
-- Códigos de verificação por WhatsApp (Evolution API própria da plataforma) ou por e-mail (WA-01).
-- usuario_celular: uma linha por usuário com as preferências de códigos. numero nulo = sem celular (só o canal e-mail). verificado_em nulo =
-- número ainda não confirmado (pendente). alterado_em é o instante em que o número atual foi confirmado: a recuperação da senha por
-- WhatsApp só vale depois da carência (troca de chip, SIM swap). canal é o canal preferido dos códigos (o e-mail vale sempre e é a
-- reserva automática se o WhatsApp falhar). codigo_2fa_em: a pessoa ligou «receber código» (WhatsApp ou e-mail) como segundo fator.
CREATE TABLE usuario_celular (
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  numero        text CHECK (numero ~ '^\+55[1-9][0-9]9[0-9]{8}$'),
  verificado_em timestamptz,
  alterado_em   timestamptz NOT NULL DEFAULT now(),
  canal         text NOT NULL DEFAULT 'whatsapp' CHECK (canal IN ('whatsapp', 'email')),
  codigo_2fa_em timestamptz,
  criado_em     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id),
  CHECK (verificado_em IS NULL OR numero IS NOT NULL)
);
CREATE INDEX ON usuario_celular (tenant_id);

-- codigos_verificacao: só o HMAC do código, com validade e tentativas. canal é por onde ele foi (muda para email na reserva).
CREATE TABLE codigos_verificacao (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  finalidade  text NOT NULL CHECK (finalidade IN ('verificar', 'recuperar', 'entrada', 'confirmar')),
  numero      text,
  canal       text NOT NULL DEFAULT 'whatsapp' CHECK (canal IN ('whatsapp', 'email')),
  hash        text NOT NULL,
  expira_em   timestamptz NOT NULL,
  tentativas  integer NOT NULL DEFAULT 0,
  usado_em    timestamptz,
  criado_em   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON codigos_verificacao (user_id, finalidade, criado_em DESC);
CREATE INDEX ON codigos_verificacao (tenant_id);

-- codigos_envios: o registro de cada envio, que sustenta os tetos (por destino, por empresa e da plataforma para o WhatsApp).
CREATE TABLE codigos_envios (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  finalidade  text NOT NULL,
  numero_hash text NOT NULL,           -- HMAC do destino (número ou e-mail): conta envios por destino sem guardá-lo aqui
  canal       text NOT NULL DEFAULT 'whatsapp' CHECK (canal IN ('whatsapp', 'email')),
  provedor    text NOT NULL,
  status      text NOT NULL DEFAULT 'pendente' CHECK (status IN ('pendente', 'enviado', 'falhou')),
  criado_em   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON codigos_envios (tenant_id, criado_em);
CREATE INDEX ON codigos_envios (numero_hash, criado_em);
CREATE INDEX ON codigos_envios (criado_em);

ALTER TABLE usuario_celular ENABLE ROW LEVEL SECURITY;
ALTER TABLE codigos_verificacao ENABLE ROW LEVEL SECURITY;
ALTER TABLE codigos_envios ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON usuario_celular USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE POLICY tenant_isolation ON codigos_verificacao USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE POLICY tenant_isolation ON codigos_envios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

GRANT SELECT, INSERT, UPDATE, DELETE ON usuario_celular, codigos_verificacao TO nitrous_app;
GRANT SELECT, INSERT, UPDATE ON codigos_envios TO nitrous_app;

SELECT app_fk_tenant();

-- Fluxos sem sessão (recuperar a senha por código e entrar com o código) rodam como nitrous_sys: leem o celular, gravam e conferem
-- códigos e contam/gravam envios (inclusive o teto da plataforma inteira). Nunca alteram nem apagam o celular.
GRANT SELECT ON usuario_celular TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE, DELETE ON codigos_verificacao TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE ON codigos_envios TO nitrous_sys;
CREATE POLICY sys_ler ON usuario_celular FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_ler ON codigos_verificacao FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON codigos_verificacao FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE POLICY sys_atualizar ON codigos_verificacao FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);
CREATE POLICY sys_apagar ON codigos_verificacao FOR DELETE TO nitrous_sys USING (true);
CREATE POLICY sys_ler ON codigos_envios FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON codigos_envios FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE POLICY sys_atualizar ON codigos_envios FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);

-- +goose Down
DROP TABLE codigos_envios;
DROP TABLE codigos_verificacao;
DROP TABLE usuario_celular;
