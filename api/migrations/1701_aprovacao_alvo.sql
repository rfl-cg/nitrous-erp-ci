-- +goose Up
-- Somente a impressão digital sai do banco. A função usa o RLS do chamador.
-- +goose StatementBegin
CREATE FUNCTION app_hash_aprovacao(tipo_alvo text, alvo uuid) RETURNS bytea LANGUAGE sql STABLE AS $$
 SELECT sha256(convert_to(coalesce(
 (SELECT jsonb_build_array(p.loja_id,p.cliente_id,p.vendedor_id,p.desconto,p.desconto_tipo,p.frete,p.total,
 (SELECT jsonb_agg(jsonb_build_array(i.item_id,i.quantidade,i.valor_unit,i.desconto,i.desconto_tipo,i.subtotal) ORDER BY ordem)
 FROM pedido_itens i WHERE i.pedido_id=p.id)) FROM pedidos p WHERE tipo_alvo='venda' AND p.id=alvo AND p.deleted_at IS NULL),
 (SELECT jsonb_build_array(c.loja_id,c.fornecedor_id,c.total,to_jsonb(f),
 (SELECT jsonb_agg(to_jsonb(i) ORDER BY ordem) FROM compra_itens i WHERE i.compra_id=c.id))
 FROM compras c LEFT JOIN pessoas f ON f.id=c.fornecedor_id WHERE tipo_alvo IN ('pagamento','compra') AND c.id=alvo AND c.deleted_at IS NULL),
 (SELECT jsonb_build_array(l.loja_id,l.valor,l.juros,l.desconto,l.conta_bancaria_id,l.pessoa_id,l.funcionario_id,to_jsonb(f),to_jsonb(b))
 FROM lancamentos l LEFT JOIN pessoas f ON f.id=l.pessoa_id LEFT JOIN contas_bancarias b ON b.id=l.conta_bancaria_id
 WHERE tipo_alvo='pagamento' AND l.id=alvo AND l.deleted_at IS NULL AND l.cancelado_em IS NULL),
 (SELECT jsonb_build_array(c.loja_id,c.cliente_id,c.valor,to_jsonb(p)) FROM creditos_cliente c JOIN pessoas p ON p.id=c.cliente_id
 WHERE tipo_alvo='pagamento' AND c.id=alvo AND c.cancelado_em IS NULL)
 )::text,'UTF8'))
$$;
-- +goose StatementEnd
-- +goose Down
DROP FUNCTION app_hash_aprovacao(text,uuid);
