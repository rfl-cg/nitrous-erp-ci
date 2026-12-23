-- MP-04c: o histórico de envios do pedido guarda qual mensagem da fila é a dele. A que a fila segura só na hora de enviar (saída
-- do contato, janela do WhatsApp oficial, canal desligado) passa a aparecer como «retido», não «enviado».
-- +goose Up
ALTER TABLE pedido_envios ADD COLUMN outbox_id uuid REFERENCES msg_outbox(id) ON DELETE SET NULL;
SELECT app_fk_tenant();
CREATE INDEX pedido_envios_outbox_id_fk_idx ON pedido_envios (tenant_id, outbox_id);

-- +goose Down
ALTER TABLE pedido_envios DROP COLUMN outbox_id;
