-- +goose Up
-- VALE-02: a venda aberta a partir de uma troca guarda a devolução de origem (a abertura é idempotente por devolução).
-- O índice único garante uma venda por troca (a excluída libera outra). Ele filtra também deleted_at, então a guarda
-- TestArquiteturaFKCompostaTemIndice não o aceita para a FK composta (só aceita sem filtro ou «coluna IS NOT NULL»): o índice da FK vai à parte.
ALTER TABLE pedidos ADD COLUMN devolucao_origem_id uuid REFERENCES devolucoes(id);
CREATE UNIQUE INDEX pedidos_devolucao_origem_uq ON pedidos (tenant_id, devolucao_origem_id) WHERE devolucao_origem_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX pedidos_devolucao_origem_idx ON pedidos (tenant_id, devolucao_origem_id) WHERE devolucao_origem_id IS NOT NULL;
SELECT app_fk_tenant();

-- +goose Down
DROP INDEX IF EXISTS pedidos_devolucao_origem_idx;
DROP INDEX IF EXISTS pedidos_devolucao_origem_uq;
ALTER TABLE pedidos DROP COLUMN IF EXISTS devolucao_origem_id;
