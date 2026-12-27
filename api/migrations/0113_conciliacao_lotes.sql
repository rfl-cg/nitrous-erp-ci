-- +goose Up
-- OE-14: conciliação em lote. Cada lote é uma operação atômica sobre várias linhas de um extrato (aceitar as marcadas,
-- aceitar as de confiança alta ou as que as regras resolveram sozinhas na importação). A linha guarda o lote e a regra
-- salva que a resolveu; desfazer o lote desfaz as linhas dele.

CREATE TABLE conciliacao_lotes (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id),
  extrato_id   uuid NOT NULL REFERENCES extratos(id) ON DELETE CASCADE,
  origem       text NOT NULL CHECK (origem IN ('selecionadas','limite','importacao')),
  limite       int CHECK (limite IS NULL OR limite BETWEEN 1 AND 100),
  linhas       int NOT NULL DEFAULT 0,
  criados      int NOT NULL DEFAULT 0,
  baixados     int NOT NULL DEFAULT 0,
  total        numeric(14,2) NOT NULL DEFAULT 0,
  criado_por   text NOT NULL DEFAULT '',
  created_by   uuid,
  created_at   timestamptz NOT NULL DEFAULT now(),
  desfeito_em  timestamptz,
  desfeito_por text
);
CREATE INDEX ON conciliacao_lotes (tenant_id, extrato_id, created_at DESC);

ALTER TABLE extrato_linhas
  ADD COLUMN lote_id  uuid REFERENCES conciliacao_lotes(id),
  ADD COLUMN regra_id uuid REFERENCES conciliacao_regras(id);
CREATE INDEX ON extrato_linhas (tenant_id, lote_id) WHERE lote_id IS NOT NULL;
CREATE INDEX ON extrato_linhas (tenant_id, regra_id) WHERE regra_id IS NOT NULL;

-- +goose StatementBegin
DO $$
BEGIN
  EXECUTE 'ALTER TABLE conciliacao_lotes ENABLE ROW LEVEL SECURITY';
  EXECUTE 'CREATE POLICY tenant_isolation ON conciliacao_lotes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())';
END $$;
-- +goose StatementEnd

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE extrato_linhas DROP COLUMN lote_id, DROP COLUMN regra_id;
DROP TABLE conciliacao_lotes CASCADE;
