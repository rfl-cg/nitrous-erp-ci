-- YT-07: emissão de NF-e e NFC-e em lote a partir das vendas selecionadas. O lote e o resultado de cada venda ficam gravados
-- (a fila roda no servidor e sobrevive ao fechamento da aba). A emissão em si continua nos mesmos services da nota avulsa.
-- +goose Up
CREATE TABLE notas_lotes (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  modelo        smallint NOT NULL CHECK (modelo IN (55, 65)),
  emitir        boolean NOT NULL DEFAULT true,
  status        text NOT NULL DEFAULT 'pendente' CHECK (status IN ('pendente', 'executando', 'concluido', 'cancelado', 'interrompido', 'pausado')),
  cancelar      boolean NOT NULL DEFAULT false,
  pausa_motivo  text NOT NULL DEFAULT '',
  criado_por    uuid,
  criado_por_nome text NOT NULL DEFAULT '',
  created_at    timestamptz NOT NULL DEFAULT now(),
  atualizado_em timestamptz NOT NULL DEFAULT now(),
  concluido_em  timestamptz
);
CREATE INDEX notas_lotes_recentes ON notas_lotes (tenant_id, created_at DESC);
ALTER TABLE notas_lotes ENABLE ROW LEVEL SECURITY;
ALTER TABLE notas_lotes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON notas_lotes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

CREATE TABLE notas_lote_itens (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  lote_id       uuid NOT NULL REFERENCES notas_lotes(id) ON DELETE CASCADE,
  pedido_id     uuid NOT NULL REFERENCES pedidos(id),
  loja_id       uuid NOT NULL REFERENCES lojas(id),
  ordem         int NOT NULL,
  numero_venda  bigint,
  cliente_nome  text NOT NULL DEFAULT '',
  status        text NOT NULL DEFAULT 'pendente' CHECK (status IN ('pendente', 'processando', 'autorizada', 'gerada', 'rejeitada', 'pulada', 'cancelada')),
  nota_id       uuid REFERENCES notas_fiscais(id),
  nota_numero   bigint,
  motivo        text NOT NULL DEFAULT '',
  tentativas    int NOT NULL DEFAULT 0,
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (lote_id, pedido_id)
);
CREATE INDEX notas_lote_itens_lote ON notas_lote_itens (lote_id, ordem);
CREATE INDEX notas_lote_itens_pedido ON notas_lote_itens (pedido_id);
ALTER TABLE notas_lote_itens ENABLE ROW LEVEL SECURITY;
ALTER TABLE notas_lote_itens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON notas_lote_itens USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE notas_lote_itens;
DROP TABLE notas_lotes;
