-- FIN-05: a nota de serviço guarda de qual conta a receber nasceu o rascunho («Emitir nota de serviço»). Uma conta, uma nota
-- ativa: o índice parcial segue a regra da venda (notas_servico_pedido_ativa_uq). O histórico (audit_log) é só registro.

-- +goose Up
ALTER TABLE notas_servico ADD COLUMN lancamento_id uuid REFERENCES lancamentos(id) ON DELETE SET NULL;
CREATE UNIQUE INDEX notas_servico_lancamento_ativa_uq ON notas_servico (tenant_id, lancamento_id)
  WHERE lancamento_id IS NOT NULL AND deleted_at IS NULL AND status NOT IN ('cancelada','reprovada','denegada');
-- Para o ON DELETE SET NULL e as buscas por conta não varrerem a tabela (o índice único acima é parcial).
CREATE INDEX notas_servico_lancamento_idx ON notas_servico (tenant_id, lancamento_id) WHERE lancamento_id IS NOT NULL;

SELECT app_fk_tenant();

-- +goose Down
DROP INDEX notas_servico_lancamento_idx;
DROP INDEX notas_servico_lancamento_ativa_uq;
ALTER TABLE notas_servico DROP COLUMN lancamento_id;
