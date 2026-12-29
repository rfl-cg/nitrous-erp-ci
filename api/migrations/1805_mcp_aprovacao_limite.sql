-- PERM-30b: o pedido do agente que falhou por falta de aprovação de um limite aponta o pedido de aprovação aberto do documento.

-- +goose Up
ALTER TABLE mcp_aprovacoes ADD COLUMN aprovacao_id uuid REFERENCES aprovacoes(id);
CREATE INDEX mcp_aprovacoes_aprovacao_idx ON mcp_aprovacoes (tenant_id, aprovacao_id) WHERE aprovacao_id IS NOT NULL;

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE mcp_aprovacoes DROP COLUMN aprovacao_id;
