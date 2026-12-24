-- +goose Up
SET LOCAL lock_timeout = '10s';

-- aprovacoes-56. Q14: o limite que barrou a execução de um pedido do agente, para quem pode liberar no mesmo clique.
-- Q11: valor por item abaixo do qual a alçada aceita aprovação em lote; vazio (o padrão) = lote indisponível.
-- A liberação nasce desligada: só o administrador liga (mcp_config.liberar_limite).
ALTER TABLE mcp_aprovacoes ADD COLUMN limite_barrado jsonb;
ALTER TABLE mcp_config ADD COLUMN liberar_limite boolean NOT NULL DEFAULT false;
ALTER TABLE acesso_config ADD COLUMN aprovar_lote_abaixo numeric(14,2) CHECK (aprovar_lote_abaixo > 0);

-- A impressão do documento aprovado ignora o que a própria gravação muda antes de conferir a aprovação: a linha opcional que o cliente não
-- aceitou (sai quando o orçamento vira venda) e a marca de custo médio aplicado nas linhas da compra (ligada na entrada do estoque, antes da
-- baixa automática). Documento sem opcional e sem a marca ligada tem a mesma impressão de antes.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_hash_aprovacao(tipo_alvo text, alvo uuid) RETURNS bytea LANGUAGE sql STABLE AS $$
 SELECT sha256(convert_to(coalesce(
 (SELECT jsonb_build_array(p.loja_id,p.cliente_id,p.vendedor_id,p.desconto,p.desconto_tipo,p.frete,p.total,
 (SELECT jsonb_agg(jsonb_build_array(i.item_id,i.quantidade,i.valor_unit,i.desconto,i.desconto_tipo,i.subtotal) ORDER BY ordem)
 FROM pedido_itens i WHERE i.pedido_id=p.id AND (NOT i.opcional OR i.opcional_aceito IS TRUE))) FROM pedidos p WHERE tipo_alvo='venda' AND p.id=alvo AND p.deleted_at IS NULL),
 (SELECT jsonb_build_array(c.loja_id,c.fornecedor_id,c.total,to_jsonb(f),
 (SELECT jsonb_agg(jsonb_set(to_jsonb(i), '{custo_medio_aplicado}', 'false') ORDER BY ordem) FROM compra_itens i WHERE i.compra_id=c.id))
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
-- A impressão volta à regra anterior.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_hash_aprovacao(tipo_alvo text, alvo uuid) RETURNS bytea LANGUAGE sql STABLE AS $$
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
ALTER TABLE acesso_config DROP COLUMN aprovar_lote_abaixo;
ALTER TABLE mcp_config DROP COLUMN liberar_limite;
ALTER TABLE mcp_aprovacoes DROP COLUMN limite_barrado;
