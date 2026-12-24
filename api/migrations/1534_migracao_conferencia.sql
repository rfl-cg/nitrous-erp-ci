-- MIG-02: conferência da migração do GestãoClick pela API. Cada conferência (rodada) é ligada a uma execução e guarda uma linha
-- por recurso (total na origem × no Nitrous) e por conferência de valor (saldo de estoque por loja, contas em aberto, clientes
-- ativos), com a lista de registros que divergem. O relatório (PDF e CSV) fica no armazenamento de arquivos; aqui só as chaves.
-- +goose Up
CREATE TABLE migracao_conferencia_rodadas (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  execucao_id     uuid NOT NULL REFERENCES migracao_gc_execucoes(id) ON DELETE CASCADE,
  versao          int NOT NULL,
  automatica      boolean NOT NULL DEFAULT false,
  leve            boolean NOT NULL DEFAULT false,
  diferencas      int NOT NULL DEFAULT 0,
  estado          text NOT NULL CHECK (estado IN ('ok', 'diferenca')),
  pdf_key         text NOT NULL DEFAULT '',
  csv_key         text NOT NULL DEFAULT '',
  criado_por      uuid,
  criado_por_nome text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX migracao_conferencia_rodadas_execucao ON migracao_conferencia_rodadas (tenant_id, execucao_id, created_at DESC);
ALTER TABLE migracao_conferencia_rodadas ENABLE ROW LEVEL SECURITY;
ALTER TABLE migracao_conferencia_rodadas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON migracao_conferencia_rodadas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE migracao_conferencias (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  rodada_id    uuid NOT NULL REFERENCES migracao_conferencia_rodadas(id) ON DELETE CASCADE,
  execucao_id  uuid NOT NULL REFERENCES migracao_gc_execucoes(id) ON DELETE CASCADE,
  ordem        int NOT NULL DEFAULT 0,
  recurso      text NOT NULL,
  tipo         text NOT NULL CHECK (tipo IN ('contagem', 'valor')),
  rotulo       text NOT NULL DEFAULT '',
  origem       numeric(20,4) NOT NULL DEFAULT 0,
  destino      numeric(20,4) NOT NULL DEFAULT 0,
  diferenca    numeric(20,4) NOT NULL DEFAULT 0,
  erros        int NOT NULL DEFAULT 0,
  ignorados    int NOT NULL DEFAULT 0,
  estado       text NOT NULL CHECK (estado IN ('ok', 'diferenca', 'nao_conferido')),
  observacao   text NOT NULL DEFAULT '',
  divergencias jsonb NOT NULL DEFAULT '[]',
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX migracao_conferencias_rodada ON migracao_conferencias (tenant_id, rodada_id, ordem);
CREATE INDEX migracao_conferencias_execucao ON migracao_conferencias (tenant_id, execucao_id);
ALTER TABLE migracao_conferencias ENABLE ROW LEVEL SECURITY;
ALTER TABLE migracao_conferencias FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON migracao_conferencias USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE migracao_conferencias;
DROP TABLE migracao_conferencia_rodadas;
