-- IA-01: o Assistente que age. A conversa e as mensagens (por pessoa) e as ações propostas pelo modelo: o modelo só propõe, o servidor
-- grava a proposta aqui (estado 'proposta') e só o clique de uma pessoa a executa, pelo mesmo service da tela.
-- +goose Up
CREATE TABLE ia_conversas (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  usuario_id  uuid NOT NULL REFERENCES users(id),
  titulo      text NOT NULL DEFAULT '',
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ia_conversas_usuario ON ia_conversas (tenant_id, usuario_id, created_at DESC);
ALTER TABLE ia_conversas ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_conversas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_conversas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE ia_mensagens (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conversa_id  uuid NOT NULL REFERENCES ia_conversas(id) ON DELETE CASCADE,
  usuario_id   uuid NOT NULL REFERENCES users(id),
  papel        text NOT NULL CHECK (papel IN ('usuario', 'assistente')),
  conteudo     text NOT NULL,
  ferramentas  jsonb NOT NULL DEFAULT '[]',
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ia_mensagens_conversa ON ia_mensagens (tenant_id, conversa_id, created_at);
CREATE INDEX ia_mensagens_taxa ON ia_mensagens (tenant_id, usuario_id, created_at DESC);
ALTER TABLE ia_mensagens ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_mensagens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_mensagens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE ia_acoes (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  conversa_id    uuid REFERENCES ia_conversas(id) ON DELETE SET NULL,
  usuario_id     uuid NOT NULL REFERENCES users(id),
  ferramenta     text NOT NULL,
  argumentos     jsonb NOT NULL,
  cartao         jsonb NOT NULL,
  estado         text NOT NULL DEFAULT 'proposta' CHECK (estado IN ('proposta', 'executando', 'confirmada', 'cancelada', 'expirada', 'falhou')),
  substitui_id   uuid REFERENCES ia_acoes(id),
  resultado      jsonb,
  erro           text,
  expira_em      timestamptz NOT NULL,
  confirmada_em  timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ia_acoes_usuario ON ia_acoes (tenant_id, usuario_id, created_at DESC);
CREATE INDEX ia_acoes_estado ON ia_acoes (tenant_id, estado, expira_em);
ALTER TABLE ia_acoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_acoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_acoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE ia_acoes, ia_mensagens, ia_conversas;
