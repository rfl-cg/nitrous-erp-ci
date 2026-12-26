-- +goose Up
SET LOCAL lock_timeout = '10s';

-- O livro-razão dos tetos acumulados (PERM-12) passa a receber também a baixa de pagamento (teto do dia) e a compra (teto do mês):
-- `pedido_id` é o id do documento que consome (pedido, baixa ou compra; ids v7 nunca se repetem). A coluna mantém o nome para a
-- imagem anterior continuar funcionando (kamal rollback).
ALTER TABLE limite_consumo_eventos
 DROP CONSTRAINT IF EXISTS limite_consumo_eventos_pedido_id_fkey,
 DROP CONSTRAINT IF EXISTS limite_consumo_eventos_pedido_id_tenant_fk;
-- O aumento feito num dia ou mês seguinte conta naquele período, em outra linha; `documento_id` a prende ao documento.
ALTER TABLE limite_consumo_eventos ADD COLUMN documento_id uuid;
CREATE INDEX limite_eventos_documento ON limite_consumo_eventos(tenant_id,documento_id) WHERE documento_id IS NOT NULL;

-- +goose Down
-- Só o consumo de pedidos cabe na chave antiga: o dos outros documentos sai e o saldo é refeito pela reconciliação diária.
DELETE FROM limite_consumo_eventos e WHERE NOT EXISTS (SELECT 1 FROM pedidos p WHERE p.id=e.pedido_id);
ALTER TABLE limite_consumo_eventos DROP COLUMN documento_id;
ALTER TABLE limite_consumo_eventos
 ADD CONSTRAINT limite_consumo_eventos_pedido_id_fkey FOREIGN KEY (pedido_id) REFERENCES pedidos(id),
 ADD CONSTRAINT limite_consumo_eventos_pedido_id_tenant_fk FOREIGN KEY (tenant_id,pedido_id) REFERENCES pedidos(tenant_id,id);
