-- +goose Up
SET LOCAL lock_timeout = '10s';

-- VU-30 (vendedor-dia-59): o «Fazer pedido» do check-in gravava a visita como venda na hora, mesmo que o vendedor desistisse.
-- Agora a visita nasce «em_andamento» com esta marca e só passa a «pedido» quando o pedido existe. Visitas já gravadas não mudam.
ALTER TABLE visitas ADD COLUMN aguarda_pedido boolean NOT NULL DEFAULT false;
CREATE INDEX visitas_aguarda_pedido ON visitas (tenant_id, pessoa_id, dia) WHERE aguarda_pedido;

-- +goose Down
SET LOCAL lock_timeout = '10s';
DROP INDEX visitas_aguarda_pedido;
ALTER TABLE visitas DROP COLUMN aguarda_pedido;
