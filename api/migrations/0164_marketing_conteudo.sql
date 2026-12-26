-- +goose Up
ALTER TABLE mk_envios ADD COLUMN html text NOT NULL DEFAULT '';
CREATE INDEX mk_envios_cliente ON mk_envios (tenant_id,cliente_id);
CREATE INDEX mk_eventos_cliques ON mk_eventos (envio_id,ocorrido_em DESC) WHERE tipo='click';

SELECT app_fk_tenant();

-- +goose Down
DROP INDEX mk_eventos_cliques, mk_envios_cliente;
ALTER TABLE mk_envios DROP COLUMN html;
