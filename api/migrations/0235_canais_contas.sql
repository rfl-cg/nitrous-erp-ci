-- CV-01: base dos Canais de venda (Mercado Livre, Shopee). Contas conectadas, credenciais cifradas, estado do OAuth e registro de atividade.
-- Uma conta conectada atende UMA loja do Nitrous e só vendedor PJ (decisão do Rafael, 29/11/2026). docs/modulos/canais-venda.md §4.
-- +goose Up
CREATE TABLE mkt_contas (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  canal           text NOT NULL CHECK (canal ~ '^[a-z][a-z0-9_]{1,19}$'),
  apelido         text NOT NULL DEFAULT '',
  loja_id         uuid NOT NULL REFERENCES lojas(id),
  canal_venda_id  uuid REFERENCES canais_venda(id),
  ext_conta_id    text NOT NULL,
  tipo_pessoa     text NOT NULL DEFAULT 'PJ' CHECK (tipo_pessoa IN ('PJ', 'PF')),
  situacao        text NOT NULL DEFAULT 'conectada' CHECK (situacao IN ('conectada', 'reconectar', 'desconectada')),
  escopos         text[] NOT NULL DEFAULT '{}',
  conectada_em    timestamptz NOT NULL DEFAULT now(),
  ultima_sync_em  timestamptz,
  marco_pedidos   timestamptz,
  erro_codigo     text NOT NULL DEFAULT '',
  erro_msg        text NOT NULL DEFAULT '',
  config          jsonb NOT NULL DEFAULT '{}' CHECK (config->>'sync_min' IS NULL OR config->>'sync_min' ~ '^[0-9]{1,4}$'),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);
-- A conta do canal só liga a uma empresa por vez (a desconectada libera a conta externa).
CREATE UNIQUE INDEX mkt_contas_ext_uq ON mkt_contas (canal, ext_conta_id) WHERE situacao <> 'desconectada';
CREATE INDEX mkt_contas_loja ON mkt_contas (tenant_id, loja_id);
ALTER TABLE mkt_contas ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_contas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_contas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Tokens sempre cifrados (cofre AES-256-GCM com subchave própria; o contexto autenticado inclui empresa e conta).
-- A linha é travada (FOR UPDATE) para serializar a renovação: o refresh token do canal gira e só vale uma vez.
CREATE TABLE mkt_credenciais (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id           uuid NOT NULL UNIQUE REFERENCES mkt_contas(id) ON DELETE CASCADE,
  access_cifrado     bytea NOT NULL,
  refresh_cifrado    bytea NOT NULL,
  expira_em          timestamptz NOT NULL,
  refresh_expira_em  timestamptz,
  versao             int NOT NULL DEFAULT 1,
  renovada_em        timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE mkt_credenciais ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_credenciais FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_credenciais USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Estado do OAuth: uso único, vence em minutos. O "state" que vai ao canal é só um envelope cifrado deste registro.
CREATE TABLE mkt_oauth_estados (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  canal       text NOT NULL,
  loja_id     uuid NOT NULL REFERENCES lojas(id),
  apelido     text NOT NULL DEFAULT '',
  user_id     uuid,
  -- hash (SHA-256) do nonce que foi para o navegador de quem iniciou, num cookie HttpOnly: o retorno só vale no mesmo navegador
  nonce_hash  bytea NOT NULL,
  expira_em   timestamptz NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE mkt_oauth_estados ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_oauth_estados FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_oauth_estados USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Atividade da conta (sincronizações, falhas, reconexões). Sem dados do comprador nem tokens.
CREATE TABLE mkt_log (
  id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conta_id  uuid NOT NULL REFERENCES mkt_contas(id) ON DELETE CASCADE,
  tipo      text NOT NULL,
  nivel     text NOT NULL DEFAULT 'info' CHECK (nivel IN ('info', 'aviso', 'erro')),
  mensagem  text NOT NULL,
  detalhe   jsonb NOT NULL DEFAULT '{}',
  em        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mkt_log_conta ON mkt_log (tenant_id, conta_id, em DESC);
CREATE INDEX mkt_log_em ON mkt_log (em);
ALTER TABLE mkt_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE mkt_log FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mkt_log USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE mkt_log;
DROP TABLE mkt_oauth_estados;
DROP TABLE mkt_credenciais;
DROP TABLE mkt_contas;
