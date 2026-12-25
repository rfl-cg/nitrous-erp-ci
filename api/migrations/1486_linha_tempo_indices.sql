-- +goose Up
-- CRM-G01 (linha do tempo do cliente): índices das consultas por cliente que ainda não tinham.
CREATE INDEX IF NOT EXISTS msg_outbox_destino_idx ON msg_outbox (tenant_id, destino, criado_em DESC) WHERE finalidade = 'cliente';
CREATE INDEX IF NOT EXISTS notas_fiscais_destinatario_idx ON notas_fiscais (tenant_id, destinatario_id) WHERE deleted_at IS NULL AND destinatario_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS agenda_itens_pessoa_idx ON agenda_itens (tenant_id, pessoa_id) WHERE deleted_at IS NULL AND pessoa_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS agenda_itens_pessoa_idx;
DROP INDEX IF EXISTS notas_fiscais_destinatario_idx;
DROP INDEX IF EXISTS msg_outbox_destino_idx;
