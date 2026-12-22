-- EMP-02: grupo econômico. A mesma pessoa entra uma vez e troca de empresa sem novo login.
-- Exceção deliberada à regra 2 (como contador_contas, 0252): o grupo cruza empresas, então estas tabelas são da PLATAFORMA: a empresa
-- é empresa_id (não tenant_id) e não há policy tenant_isolation. O papel nitrous_app não tem acesso a elas; só o nitrous_sys (SysTx), com GRANT mínimo e policies sys_*
-- (padrão da 0038). Cada pessoa tem UM usuário-membro por empresa (e-mail técnico não entregável e senha bloqueada), com o grupo de
-- acesso e as lojas da própria empresa: nada é herdado entre empresas. O e-mail de login continua único em users (users_email_uq).
-- +goose Up
CREATE TABLE grupos_economicos (
  id         uuid PRIMARY KEY,
  nome       text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

-- Um vínculo liga a pessoa (pessoa_id) a UM usuário de uma empresa. membro = false é a conta de origem (a que faz login com
-- e-mail e senha); membro = true é o usuário técnico criado para ela em outra empresa do grupo. Revogar desativa o vínculo.
CREATE TABLE grupo_vinculos (
  id          uuid PRIMARY KEY,
  grupo_id    uuid NOT NULL REFERENCES grupos_economicos(id),
  pessoa_id   uuid NOT NULL,
  empresa_id  uuid NOT NULL REFERENCES tenants(id),
  user_id     uuid NOT NULL REFERENCES users(id),
  nome        text NOT NULL,
  membro      boolean NOT NULL,
  ativo       boolean NOT NULL DEFAULT true,
  revogado_em timestamptz,
  revogado_por text NOT NULL DEFAULT '',
  created_at  timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT grupo_vinculos_pessoa_tenant_uq UNIQUE (pessoa_id, empresa_id),
  CONSTRAINT grupo_vinculos_user_uq UNIQUE (user_id)
);
CREATE INDEX grupo_vinculos_grupo_idx ON grupo_vinculos (grupo_id);
CREATE INDEX grupo_vinculos_tenant_idx ON grupo_vinculos (empresa_id) WHERE ativo;

-- Convite do administrador de uma empresa (empresa_id) a outra empresa: o código (só o hash fica) é aceito por um administrador da
-- empresa de destino logado nela. Uso único, com validade.
CREATE TABLE grupo_convites (
  id               uuid PRIMARY KEY,
  grupo_id         uuid NOT NULL REFERENCES grupos_economicos(id),
  empresa_id       uuid NOT NULL REFERENCES tenants(id),
  user_id          uuid NOT NULL REFERENCES users(id),
  nome             text NOT NULL,
  grupo_acesso_id  uuid NOT NULL,
  token_hash       text NOT NULL,
  expira_em        timestamptz NOT NULL,
  estado           text NOT NULL DEFAULT 'aberto' CHECK (estado IN ('aberto', 'aceito', 'cancelado')),
  aceito_em        timestamptz,
  aceito_empresa_id uuid REFERENCES tenants(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT grupo_convites_hash_uq UNIQUE (token_hash)
);
CREATE INDEX grupo_convites_tenant_idx ON grupo_convites (empresa_id);

ALTER TABLE grupos_economicos ENABLE ROW LEVEL SECURITY;
ALTER TABLE grupos_economicos FORCE ROW LEVEL SECURITY;
ALTER TABLE grupo_vinculos ENABLE ROW LEVEL SECURITY;
ALTER TABLE grupo_vinculos FORCE ROW LEVEL SECURITY;
ALTER TABLE grupo_convites ENABLE ROW LEVEL SECURITY;
ALTER TABLE grupo_convites FORCE ROW LEVEL SECURITY;

REVOKE ALL ON grupos_economicos, grupo_vinculos, grupo_convites FROM nitrous_app;
GRANT SELECT, INSERT ON grupos_economicos TO nitrous_sys;
GRANT SELECT, INSERT ON grupo_vinculos TO nitrous_sys;
GRANT UPDATE (nome, ativo, revogado_em, revogado_por) ON grupo_vinculos TO nitrous_sys;
GRANT SELECT, INSERT ON grupo_convites TO nitrous_sys;
GRANT UPDATE (estado, aceito_em, aceito_empresa_id) ON grupo_convites TO nitrous_sys;
-- A troca de empresa marca a origem para a sessão antiga deixar de valer na hora (Verify confere a família do refresh token).
GRANT UPDATE (email_troca_revogou_sessoes) ON users TO nitrous_sys;

CREATE POLICY sys_ler ON grupos_economicos FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON grupos_economicos FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE POLICY sys_ler ON grupo_vinculos FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON grupo_vinculos FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE POLICY sys_atualizar ON grupo_vinculos FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);
CREATE POLICY sys_ler ON grupo_convites FOR SELECT TO nitrous_sys USING (true);
CREATE POLICY sys_inserir ON grupo_convites FOR INSERT TO nitrous_sys WITH CHECK (true);
CREATE POLICY sys_atualizar ON grupo_convites FOR UPDATE TO nitrous_sys USING (true) WITH CHECK (true);

-- O nome da empresa mora em tenants, que o nitrous_sys não lê: esta função devolve só (empresa, nome, usuário) dos vínculos ATIVOS
-- da pessoa dona do usuário informado (padrão SECURITY DEFINER da 0038).
-- +goose StatementBegin
CREATE FUNCTION app_grupo_empresas(p_user uuid) RETURNS TABLE (tenant_id uuid, empresa text, user_id uuid, vinculo_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT v.empresa_id, t.nome, v.user_id, v.id
  FROM grupo_vinculos me JOIN grupo_vinculos v ON v.pessoa_id = me.pessoa_id AND v.ativo
  JOIN tenants t ON t.id = v.empresa_id
  WHERE me.user_id = p_user AND me.ativo
  ORDER BY t.nome, v.created_at
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_grupo_empresas(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_grupo_empresas(uuid) TO nitrous_sys;

-- (regra 2: as FKs daqui apontam para a empresa por empresa_id; a função não acha FK com tenant_id e nada muda)
SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_grupo_empresas(uuid);
REVOKE UPDATE (email_troca_revogou_sessoes) ON users FROM nitrous_sys;
DROP TABLE grupo_convites;
DROP TABLE grupo_vinculos;
DROP TABLE grupos_economicos;
