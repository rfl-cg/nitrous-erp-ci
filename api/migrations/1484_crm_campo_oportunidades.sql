-- +goose Up
-- CRM de campo, fase 3 (oportunidades): funil de negócios maiores por cliente, separado dos pedidos. A oportunidade só vira pedido
-- quando o vendedor usa «Gerar pedido» (o fluxo de orçamento que já existe) e o pedido fica ligado a ela.
-- As etapas são da empresa (configuráveis); o motivo da perda reaproveita a lista «Motivos de perda» dos orçamentos (motivos_perda).

CREATE TABLE crm_oport_etapas (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome          text NOT NULL CHECK (length(nome) BETWEEN 1 AND 40),
  tipo          text NOT NULL CHECK (tipo IN ('aberta', 'ganha', 'perdida')),
  ordem         smallint NOT NULL DEFAULT 0,
  cor           text NOT NULL DEFAULT 'info' CHECK (cor IN ('info', 'warning', 'success', 'danger', 'neutral', 'accent')),
  probabilidade smallint NOT NULL DEFAULT 50 CHECK (probabilidade BETWEEN 0 AND 100), -- padrão da etapa; a oportunidade pode ter a sua
  ativa         boolean NOT NULL DEFAULT true,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);

CREATE TABLE crm_oportunidades (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  titulo           text NOT NULL CHECK (length(titulo) BETWEEN 1 AND 120),
  pessoa_id        uuid NOT NULL REFERENCES pessoas(id),
  vendedor_id      uuid NOT NULL REFERENCES funcionarios(id),
  etapa_id         uuid NOT NULL REFERENCES crm_oport_etapas(id),
  valor            numeric(14,2) NOT NULL DEFAULT 0 CHECK (valor >= 0),
  probabilidade    smallint CHECK (probabilidade BETWEEN 0 AND 100), -- vazio = a da etapa
  previsao         date,                                              -- data prevista do fechamento
  proxima_acao     text NOT NULL DEFAULT '' CHECK (length(proxima_acao) <= 160),
  proxima_acao_em  date,
  observacoes      text NOT NULL DEFAULT '' CHECK (length(observacoes) <= 1000),
  motivo_perda_id  uuid REFERENCES motivos_perda(id),
  perda_obs        text NOT NULL DEFAULT '' CHECK (length(perda_obs) <= 500),
  retomar_em       date,
  pedido_id        uuid REFERENCES pedidos(id),
  ganha_em         timestamptz,
  perdida_em       timestamptz,
  created_by       uuid,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  deleted_at       timestamptz
);
CREATE INDEX crm_oportunidades_vendedor_idx ON crm_oportunidades (tenant_id, vendedor_id, etapa_id) WHERE deleted_at IS NULL;
CREATE INDEX crm_oportunidades_cliente_idx ON crm_oportunidades (tenant_id, pessoa_id) WHERE deleted_at IS NULL;
-- FKs compostas (PERF-10): apagar etapa, motivo ou pedido não varre a tabela inteira
CREATE INDEX crm_oportunidades_etapa_id_fk_idx ON crm_oportunidades (tenant_id, etapa_id);
CREATE INDEX crm_oportunidades_motivo_perda_id_fk_idx ON crm_oportunidades (tenant_id, motivo_perda_id);
CREATE INDEX crm_oportunidades_pedido_id_fk_idx ON crm_oportunidades (tenant_id, pedido_id);

ALTER TABLE crm_oport_etapas ENABLE ROW LEVEL SECURITY;
ALTER TABLE crm_oport_etapas FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON crm_oport_etapas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE crm_oportunidades ENABLE ROW LEVEL SECURITY;
ALTER TABLE crm_oportunidades FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON crm_oportunidades USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE crm_oportunidades;
DROP TABLE crm_oport_etapas;
