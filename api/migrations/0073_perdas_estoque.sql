-- OE-09: perda e descarte com motivo. Uma saída de estoque que diz por que saiu (quebra, vencimento, furto, amostra, uso
-- interno), com origem própria no razão de movimentos, para ver as perdas por causa. Ajuste comum continua como era.

-- +goose Up
CREATE TABLE motivos_perda_estoque (
  id          uuid PRIMARY KEY,
  tenant_id   uuid NOT NULL REFERENCES tenants(id),
  nome        text NOT NULL,
  ordem       int NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, nome)
);
ALTER TABLE motivos_perda_estoque ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON motivos_perda_estoque USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON motivos_perda_estoque TO nitrous_app;

ALTER TABLE estoque_ajustes ADD COLUMN motivo_id uuid REFERENCES motivos_perda_estoque(id);
CREATE INDEX estoque_ajustes_motivo_idx ON estoque_ajustes (tenant_id, motivo_id) WHERE motivo_id IS NOT NULL;

ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','devolucao','migracao','perda'));

SELECT app_fk_tenant();

-- Motivos padrão: criados uma vez por empresa (as de hoje aqui, as novas no cadastro, junto de app_seed_estoque). A consulta
-- da lista nunca grava, e quem apaga um motivo não o vê voltar.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_seed_motivos_perda_estoque(t uuid) RETURNS void LANGUAGE sql AS $$
  INSERT INTO motivos_perda_estoque (id, tenant_id, nome, ordem) VALUES
    (gen_random_uuid(), t, 'Quebra', 1), (gen_random_uuid(), t, 'Vencimento', 2), (gen_random_uuid(), t, 'Furto', 3),
    (gen_random_uuid(), t, 'Amostra', 4), (gen_random_uuid(), t, 'Uso interno', 5)
  ON CONFLICT DO NOTHING;
$$;
-- +goose StatementEnd
SELECT app_seed_motivos_perda_estoque(id) FROM tenants;

-- +goose Down
DELETE FROM estoque_movimentos WHERE origem = 'perda';
ALTER TABLE estoque_movimentos DROP CONSTRAINT estoque_movimentos_origem_check;
ALTER TABLE estoque_movimentos ADD CONSTRAINT estoque_movimentos_origem_check
  CHECK (origem IN ('saldo_inicial','cadastro','ajuste','zerar','transferencia','compra','estorno_compra','venda','estorno_venda','devolucao','migracao'));
DROP INDEX estoque_ajustes_motivo_idx;
ALTER TABLE estoque_ajustes DROP COLUMN motivo_id;
DROP FUNCTION app_seed_motivos_perda_estoque(uuid);
DROP TABLE motivos_perda_estoque;
