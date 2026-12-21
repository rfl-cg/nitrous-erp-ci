-- CT-01: acesso do contador. O contador é uma conta GLOBAL (contador_contas, sem tenant_id: pessoa e credencial, como
-- tenants), porque users tem uma empresa só e e-mail único. Cada empresa o liga por um vínculo (contab_vinculos, com RLS).
-- Exceção deliberada à regra 2: contador_contas não tem tenant_id. Só o papel nitrous_sys a lê (login do contador);
-- o nitrous_app não tem acesso. O que cruza empresas passa por funções SECURITY DEFINER mínimas (padrão de 0038/0042).
-- +goose Up
CREATE TABLE contador_contas (
  id                   uuid PRIMARY KEY,
  email                text NOT NULL,
  senha_hash           text NOT NULL,
  nome                 text NOT NULL,
  telefone             text NOT NULL DEFAULT '',
  escritorio           text NOT NULL DEFAULT '',
  cnpj_escritorio      text NOT NULL DEFAULT '',
  crc                  text NOT NULL DEFAULT '',
  cpf                  text NOT NULL DEFAULT '',
  ativo                boolean NOT NULL DEFAULT true,
  totp_cifrado         bytea,
  totp_ativo           boolean NOT NULL DEFAULT false,
  totp_ultimo_passo    bigint NOT NULL DEFAULT 0,
  recuperacao_hashes   text[] NOT NULL DEFAULT '{}',
  sessao_versao        integer NOT NULL DEFAULT 0, -- «sair» incrementa: os tokens emitidos antes deixam de valer
  ultimo_login         timestamptz,
  created_at           timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX contador_contas_email_uq ON contador_contas (lower(email));

CREATE TABLE contab_vinculos (
  id               uuid PRIMARY KEY,
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  contador_id      uuid, -- sem FK: o papel da aplicação não lê contador_contas; contab_aceitar (definer) garante a existência
  email_convidado  text NOT NULL,
  nome             text NOT NULL,
  telefone         text NOT NULL DEFAULT '',
  mensagem         text NOT NULL DEFAULT '',
  status           text NOT NULL CHECK (status IN ('convidado', 'conectado', 'revogado', 'expirado')),
  escopos          text[] NOT NULL DEFAULT '{}',
  lojas            uuid[] NOT NULL DEFAULT '{}',
  convite_hash     text,
  convite_expira   timestamptz,
  convidado_por    text NOT NULL DEFAULT '',
  aceito_em        timestamptz,
  revogado_em      timestamptz,
  revogado_por     text NOT NULL DEFAULT '',
  escritorio       text NOT NULL DEFAULT '', -- copiado da conta no aceite: a empresa não lê contador_contas
  autxml_cnpj      text NOT NULL DEFAULT '',
  autxml_lojas     uuid[] NOT NULL DEFAULT '{}',
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now()
);
-- Uma empresa tem um contador ativo por vez (troca de escritório: revoga e convida o novo).
CREATE UNIQUE INDEX contab_vinculos_ativo_uq ON contab_vinculos (tenant_id) WHERE status IN ('convidado', 'conectado');
CREATE UNIQUE INDEX contab_vinculos_hash_uq ON contab_vinculos (convite_hash) WHERE convite_hash IS NOT NULL;
CREATE INDEX contab_vinculos_contador_idx ON contab_vinculos (contador_id) WHERE status = 'conectado';
ALTER TABLE contab_vinculos ENABLE ROW LEVEL SECURITY;
ALTER TABLE contab_vinculos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON contab_vinculos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- A conta do contador é só do papel sys.
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE ALL ON contador_contas FROM nitrous_app;
  END IF;
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_sys') THEN
    GRANT SELECT, INSERT, UPDATE ON contador_contas TO nitrous_sys;
  END IF;
END $$;
-- +goose StatementEnd

-- Convite: resolve o token (hash) em (empresa, vínculo). Só devolve convite ainda aberto; a validade e o e-mail
-- são conferidos por quem chama.
-- +goose StatementBegin
CREATE FUNCTION contab_convite(p_hash text) RETURNS TABLE (vinculo_id uuid, tenant_id uuid, email_convidado text, nome text, empresa text, expira timestamptz, escopos text[])
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_hash IS NULL OR p_hash = '' THEN RETURN; END IF;
  RETURN QUERY SELECT v.id, v.tenant_id, v.email_convidado, v.nome, t.nome, v.convite_expira, v.escopos
    FROM contab_vinculos v JOIN tenants t ON t.id = v.tenant_id
    WHERE v.convite_hash = p_hash AND v.status = 'convidado';
END $$;
-- +goose StatementEnd

-- Aceite atômico: só liga o vínculo se o convite está aberto, não venceu e o e-mail da conta é o convidado.
-- Uso único: apaga o hash. Devolve (empresa, vínculo) ou nada.
-- +goose StatementBegin
CREATE FUNCTION contab_aceitar(p_hash text, p_contador uuid) RETURNS TABLE (vinculo_id uuid, tenant_id uuid)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF p_hash IS NULL OR p_hash = '' THEN RETURN; END IF;
  RETURN QUERY WITH u AS (
    UPDATE contab_vinculos v SET status = 'conectado', contador_id = p_contador, convite_hash = NULL, convite_expira = NULL,
        aceito_em = now(), escritorio = c.escritorio, updated_at = now()
      FROM contador_contas c
      WHERE v.convite_hash = p_hash AND v.status = 'convidado' AND v.convite_expira > now()
        AND c.id = p_contador AND c.ativo AND lower(c.email) = lower(v.email_convidado)
      RETURNING v.id AS vid, v.tenant_id AS tid)
    SELECT u.vid, u.tid FROM u;
END $$;
-- +goose StatementEnd

-- Acesso a cada requisição do contador: o vínculo precisa estar conectado AGORA (a revogação vale na hora).
-- +goose StatementBegin
CREATE FUNCTION contab_acesso(p_contador uuid, p_tenant uuid) RETURNS TABLE (vinculo_id uuid, escopos text[], lojas uuid[], empresa text)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  RETURN QUERY SELECT v.id, v.escopos, v.lojas, t.nome
    FROM contab_vinculos v JOIN tenants t ON t.id = v.tenant_id
    WHERE v.contador_id = p_contador AND v.tenant_id = p_tenant AND v.status = 'conectado';
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION contab_convite(text), contab_aceitar(text, uuid), contab_acesso(uuid, uuid) FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_sys') THEN
    GRANT EXECUTE ON FUNCTION contab_convite(text), contab_aceitar(text, uuid), contab_acesso(uuid, uuid) TO nitrous_sys;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION contab_acesso(uuid, uuid);
DROP FUNCTION contab_aceitar(text, uuid);
DROP FUNCTION contab_convite(text);
DROP TABLE contab_vinculos;
DROP TABLE contador_contas;
