-- I-21: migração do GestãoClick pela API oficial (access-token + secret-access-token gerados no GestãoClick).
-- Conexão (tokens cifrados pelo cofre, nunca devolvidos), execuções em segundo plano com cursor por recurso, mapa de ids
-- externos (reexecutar nunca duplica), erros por registro (relatório CSV) e o histórico importado só para consulta
-- (vendas, orçamentos, compras, notas e financeiro quitado não movem estoque, não lançam financeiro e não emitem nota).
-- +goose Up
CREATE TABLE migracao_gc_conexoes (
  tenant_id      uuid PRIMARY KEY DEFAULT app_tenant() REFERENCES tenants(id),
  access_token   bytea NOT NULL,
  secret_token   bytea NOT NULL,
  final_access   text NOT NULL DEFAULT '',
  testado_em     timestamptz,
  teste_ok       boolean,
  teste_mensagem text NOT NULL DEFAULT '',
  lojas_gc       jsonb NOT NULL DEFAULT '[]',
  mapa_lojas     jsonb NOT NULL DEFAULT '{}',
  updated_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE migracao_gc_conexoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE migracao_gc_conexoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON migracao_gc_conexoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE migracao_gc_execucoes (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  status          text NOT NULL DEFAULT 'pendente' CHECK (status IN ('pendente', 'executando', 'concluida', 'cancelada', 'interrompida')),
  recursos        text[] NOT NULL,
  mapa_lojas      jsonb NOT NULL DEFAULT '{}',
  opcoes          jsonb NOT NULL DEFAULT '{}',
  progresso       jsonb NOT NULL DEFAULT '{}',
  cursor          jsonb NOT NULL DEFAULT '{}',
  cancelar        boolean NOT NULL DEFAULT false,
  mensagem        text NOT NULL DEFAULT '',
  qtd_erros       int NOT NULL DEFAULT 0,
  criado_por      uuid,
  criado_por_nome text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now(),
  atualizado_em   timestamptz NOT NULL DEFAULT now(),
  concluido_em    timestamptz
);
CREATE INDEX migracao_gc_execucoes_recentes ON migracao_gc_execucoes (tenant_id, created_at DESC);
-- uma execução de cada vez por empresa
CREATE UNIQUE INDEX migracao_gc_execucoes_ativa ON migracao_gc_execucoes (tenant_id) WHERE status IN ('pendente', 'executando');
ALTER TABLE migracao_gc_execucoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE migracao_gc_execucoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON migracao_gc_execucoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE migracao_gc_erros (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  execucao_id uuid NOT NULL REFERENCES migracao_gc_execucoes(id) ON DELETE CASCADE,
  recurso     text NOT NULL,
  loja_gc     text NOT NULL DEFAULT '',
  externo_id  text NOT NULL DEFAULT '',
  ref         text NOT NULL DEFAULT '',
  campo       text NOT NULL DEFAULT '',
  mensagem    text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX migracao_gc_erros_execucao ON migracao_gc_erros (execucao_id, created_at);
ALTER TABLE migracao_gc_erros ENABLE ROW LEVEL SECURITY;
ALTER TABLE migracao_gc_erros FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON migracao_gc_erros USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Mapa de ids: o registro do GestãoClick (recurso + id externo) → o registro do Nitrous. É o que torna a migração idempotente.
CREATE TABLE migracao_gc_ids (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  recurso     text NOT NULL,
  externo_id  text NOT NULL,
  nitrous_id  uuid NOT NULL,
  hash        text NOT NULL DEFAULT '',
  execucao_id uuid REFERENCES migracao_gc_execucoes(id) ON DELETE SET NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, recurso, externo_id)
);
CREATE INDEX migracao_gc_ids_nitrous ON migracao_gc_ids (tenant_id, nitrous_id);
ALTER TABLE migracao_gc_ids ENABLE ROW LEVEL SECURITY;
ALTER TABLE migracao_gc_ids FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON migracao_gc_ids USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Histórico importado: só consulta. A nota é ligada ao XML importado no Fiscal pela chave de acesso, na leitura.
CREATE TABLE migracao_gc_historico (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  tipo         text NOT NULL CHECK (tipo IN ('venda', 'orcamento', 'compra', 'nfe', 'nfce', 'nfse', 'nfe_entrada', 'recebimento', 'pagamento')),
  externo_id   text NOT NULL,
  loja_id      uuid REFERENCES lojas(id),
  pessoa_id    uuid REFERENCES pessoas(id) ON DELETE SET NULL,
  pessoa_nome  text NOT NULL DEFAULT '',
  numero       text NOT NULL DEFAULT '',
  data         date,
  valor_total  numeric(15,2) NOT NULL DEFAULT 0,
  situacao     text NOT NULL DEFAULT '',
  chave        text NOT NULL DEFAULT '',
  descricao    text NOT NULL DEFAULT '',
  dados        jsonb NOT NULL DEFAULT '{}',
  execucao_id  uuid REFERENCES migracao_gc_execucoes(id) ON DELETE SET NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, tipo, externo_id)
);
CREATE INDEX migracao_gc_historico_data ON migracao_gc_historico (tenant_id, tipo, data DESC);
CREATE INDEX migracao_gc_historico_pessoa ON migracao_gc_historico (tenant_id, pessoa_id) WHERE pessoa_id IS NOT NULL;
CREATE INDEX migracao_gc_historico_chave ON migracao_gc_historico (tenant_id, chave) WHERE chave <> '';
ALTER TABLE migracao_gc_historico ENABLE ROW LEVEL SECURITY;
ALTER TABLE migracao_gc_historico FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON migracao_gc_historico USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE migracao_gc_historico;
DROP TABLE migracao_gc_ids;
DROP TABLE migracao_gc_erros;
DROP TABLE migracao_gc_execucoes;
DROP TABLE migracao_gc_conexoes;
