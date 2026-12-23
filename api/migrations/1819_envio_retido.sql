-- +goose Up
-- WA-CLOUD-04: a mensagem retida pela fila (sem consentimento ou fora da janela do WhatsApp oficial) deixa de constar como enviada.
ALTER TABLE pedido_envios DROP CONSTRAINT pedido_envios_status_check;
ALTER TABLE pedido_envios ADD CONSTRAINT pedido_envios_status_check CHECK (status IN ('enviado','falhou','retido'));

-- +goose Down
UPDATE pedido_envios SET status = 'falhou' WHERE status = 'retido';
ALTER TABLE pedido_envios DROP CONSTRAINT pedido_envios_status_check;
ALTER TABLE pedido_envios ADD CONSTRAINT pedido_envios_status_check CHECK (status IN ('enviado','falhou'));
