-- +goose Up
SET LOCAL lock_timeout = '10s';

-- liberacao-57: toda aprovação da alçada, em qualquer modo, fica presa ao conteúdo do documento. A impressão é uma só para todos os
-- documentos, com uma lista só de campos (app_partes_documento): quem recebe, o quê, quanto e como se paga. Itens e parcelas valem pelo
-- conteúdo, não pela posição (duas linhas iguais contam duas). Observações, número da nota, anexos, prazo de entrega, quantidade
-- recebida, rateio do frete, nome fantasia e a nossa conta pagadora não entram. «partes» guarda a impressão de cada parte, para dizer o
-- que mudou.
ALTER TABLE aprovacoes ADD COLUMN partes jsonb;

-- +goose StatementBegin
CREATE FUNCTION app_partes_documento(tipo_alvo text, alvo uuid) RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT (SELECT jsonb_object_agg(e.key, md5(e.value::text)) FROM jsonb_each(coalesce(
 (SELECT jsonb_build_object('loja',p.loja_id,'cliente',p.cliente_id,'vendedor',p.vendedor_id,
   'valor',jsonb_build_array(p.desconto,p.desconto_tipo,p.frete,p.total),
   'condicao',jsonb_build_array(p.condicao,p.condicao_pagamento_id),
   'itens',(SELECT jsonb_agg(x.v ORDER BY x.v::text COLLATE "C") FROM (SELECT jsonb_build_array(i.item_id,i.quantidade,i.valor_unit,i.desconto,i.desconto_tipo,i.subtotal) v
     FROM pedido_itens i WHERE i.pedido_id=p.id AND (NOT i.opcional OR i.opcional_aceito IS TRUE)) x),
   'parcelas',(SELECT jsonb_agg(x.v ORDER BY x.v::text COLLATE "C") FROM (SELECT jsonb_build_array(q.vencimento,q.valor,q.forma_id,q.desconto_pct,q.desconto_ate) v
     FROM pedido_parcelas q WHERE q.pedido_id=p.id) x))
  FROM pedidos p WHERE tipo_alvo='venda' AND p.id=alvo AND p.deleted_at IS NULL),
 (SELECT jsonb_build_object('loja',c.loja_id,'fornecedor',jsonb_build_array(c.fornecedor_id,f.documento,coalesce(nullif(f.razao_social,''),f.nome)),
   'valor',c.total,'condicao',c.condicao_pagamento_id,
   'itens',(SELECT jsonb_agg(x.v ORDER BY x.v::text COLLATE "C") FROM (SELECT jsonb_build_array(i.item_id,i.tipo,i.quantidade,i.unidade,i.embalagem_id,i.fator,i.custo_unit,i.desconto,i.subtotal) v
     FROM compra_itens i WHERE i.compra_id=c.id) x),
   -- à vista o vencimento é a própria data da compra: não conta
   'parcelas',(SELECT jsonb_agg(x.v ORDER BY x.v::text COLLATE "C") FROM (SELECT jsonb_build_array(CASE WHEN c.forma_pagamento<>'avista' THEN q.vencimento END,q.valor,q.forma,q.desconto_pct,q.desconto_ate) v
     FROM compra_parcelas q WHERE q.compra_id=c.id) x))
  FROM compras c LEFT JOIN pessoas f ON f.id=c.fornecedor_id WHERE tipo_alvo IN ('compra','pagamento') AND c.id=alvo AND c.deleted_at IS NULL),
 (SELECT jsonb_build_object('loja',l.loja_id,'favorecido',jsonb_build_array(l.pessoa_id,l.funcionario_id,f.documento,coalesce(nullif(f.razao_social,''),f.nome)),
   'valor',jsonb_build_array(l.valor,l.juros,l.desconto),'boleto',l.codigo_barras)
  FROM lancamentos l LEFT JOIN pessoas f ON f.id=l.pessoa_id WHERE tipo_alvo='pagamento' AND l.id=alvo AND l.deleted_at IS NULL AND l.cancelado_em IS NULL),
 (SELECT jsonb_build_object('loja',c.loja_id,'cliente',jsonb_build_array(c.cliente_id,p.documento,coalesce(nullif(p.razao_social,''),p.nome)),'valor',c.valor)
  FROM creditos_cliente c JOIN pessoas p ON p.id=c.cliente_id WHERE tipo_alvo='pagamento' AND c.id=alvo AND c.cancelado_em IS NULL)
 )) e)
$$;
-- +goose StatementEnd

-- aprovacoes-abertas:inicio
-- Os pedidos abertos passam para a impressão nova, presos ao documento como está agora: ninguém precisa aprovar de novo. Os que já tinham
-- impressão (inclusive a de 33 bytes das vendas) só passam se ela ainda confere. A venda editada depois do pedido (sem impressão) segue a
-- regra de antes por 72 horas.
UPDATE aprovacoes a SET partes = app_partes_documento(a.tipo, a.alvo_id),
  hash_alvo = '\x0357'::bytea || sha256(convert_to(app_partes_documento(a.tipo, a.alvo_id)::text, 'UTF8'))
WHERE a.estado IN ('pendente','aprovada') AND a.tipo IN ('compra','pagamento','venda') AND app_partes_documento(a.tipo, a.alvo_id) IS NOT NULL
  AND CASE WHEN a.hash_alvo IS NULL THEN a.fluxo IS NULL AND NOT EXISTS (SELECT 1 FROM pedidos p WHERE a.tipo='venda' AND p.id=a.alvo_id AND p.updated_at > a.solicitada_em)
      ELSE app_hash_confere(a.hash_alvo, a.tipo, a.alvo_id) END;
UPDATE aprovacoes SET expira_em = now() + interval '72 hours'
WHERE estado IN ('pendente','aprovada') AND tipo = 'venda' AND hash_alvo IS NULL AND fluxo IS NULL AND consumida_em IS NULL AND expira_em IS NULL;
-- aprovacoes-abertas:fim

-- A impressão única (34 bytes, marcador 0x0357). app_hash_aprovacao e _v2 seguem só para conferir o que já estava gravado com elas.
-- +goose StatementBegin
CREATE FUNCTION app_hash_documento(tipo_alvo text, alvo uuid) RETURNS bytea LANGUAGE sql STABLE AS $$
 SELECT '\x0357'::bytea || sha256(convert_to(app_partes_documento(tipo_alvo, alvo)::text, 'UTF8'))
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_hash_confere(guardado bytea, tipo_alvo text, alvo uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT coalesce(guardado = CASE octet_length(guardado) WHEN 34 THEN app_hash_documento(tipo_alvo,alvo) WHEN 33 THEN app_hash_aprovacao_v2(tipo_alvo,alvo) ELSE app_hash_aprovacao(tipo_alvo,alvo) END, false)
$$;
-- +goose StatementEnd
DROP FUNCTION app_hash_teto(text,uuid);

-- +goose Down
-- +goose StatementBegin
CREATE FUNCTION app_hash_teto(tipo_alvo text, alvo uuid) RETURNS bytea LANGUAGE sql STABLE AS $$
 SELECT '\x0357'::bytea || sha256(convert_to(coalesce(
 (SELECT jsonb_build_array(c.loja_id,c.fornecedor_id,c.total,c.condicao_pagamento_id,to_jsonb(f),
 (SELECT jsonb_agg(jsonb_build_array(i.item_id,i.tipo,i.detalhes,i.quantidade,i.unidade,i.custo_unit,i.desconto,i.subtotal,i.rateio,i.fator,
 i.lote,i.lote_validade,i.lote_fabricacao,i.embalagem_id,i.uso_consumo) ORDER BY i.ordem) FROM compra_itens i WHERE i.compra_id=c.id),
 (SELECT jsonb_agg(jsonb_build_array(q.numero,q.vencimento,q.valor,q.forma,q.desconto_pct,q.desconto_ate) ORDER BY q.numero)
 FROM compra_parcelas q WHERE q.compra_id=c.id))::text
 FROM compras c LEFT JOIN pessoas f ON f.id=c.fornecedor_id WHERE tipo_alvo IN ('pagamento','compra') AND c.id=alvo AND c.deleted_at IS NULL),
 encode(app_hash_aprovacao(tipo_alvo,alvo),'hex')),'UTF8'))
$$;
-- +goose StatementEnd
-- o que ainda vale volta para a impressão que a versão anterior confere
UPDATE aprovacoes SET hash_alvo = CASE WHEN tipo = 'venda' THEN app_hash_aprovacao_v2(tipo, alvo_id) ELSE app_hash_teto(tipo, alvo_id) END
WHERE estado IN ('pendente','aprovada') AND tipo IN ('compra','pagamento','venda') AND octet_length(hash_alvo) = 34 AND app_hash_confere(hash_alvo, tipo, alvo_id);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_hash_confere(guardado bytea, tipo_alvo text, alvo uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT coalesce(guardado = CASE octet_length(guardado) WHEN 34 THEN app_hash_teto(tipo_alvo,alvo) WHEN 33 THEN app_hash_aprovacao_v2(tipo_alvo,alvo) ELSE app_hash_aprovacao(tipo_alvo,alvo) END, false)
$$;
-- +goose StatementEnd
DROP FUNCTION app_hash_documento(text,uuid);
DROP FUNCTION app_partes_documento(text,uuid);
ALTER TABLE aprovacoes DROP COLUMN partes;
