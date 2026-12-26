-- V-02b: importar orçamentos e vendas por planilha. O documento importado é histórico: pedidos.importado impede que a situação lance
-- estoque ou financeiro (veja vendas/importar.go). importacao_mapeamentos guarda, por empresa e por tipo de importação, o último
-- mapeamento de colunas para ser reaproveitado na próxima planilha.
-- +goose Up
ALTER TABLE pedidos ADD COLUMN importado boolean NOT NULL DEFAULT false;

CREATE TABLE importacao_mapeamentos (
  tenant_id   uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  entidade    text NOT NULL CHECK (char_length(entidade) BETWEEN 1 AND 40),
  mapeamento  jsonb NOT NULL DEFAULT '{}',
  updated_by  uuid,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, entidade)
);
ALTER TABLE importacao_mapeamentos ENABLE ROW LEVEL SECURITY;
ALTER TABLE importacao_mapeamentos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON importacao_mapeamentos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE importacao_mapeamentos;
ALTER TABLE pedidos DROP COLUMN importado;
