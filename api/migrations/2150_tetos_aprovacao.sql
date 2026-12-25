-- +goose Up
SET LOCAL lock_timeout = '10s';

-- tetos-57 (L8): liberação remota dos tetos acumulados (pagamentos no dia e compras no mês) pela mesma alçada. O pedido de aprovação
-- que libera um teto guarda qual teto, o dia ou o mês em que vale e quando foi usado: uma aprovação, uma operação, no período dela.
ALTER TABLE aprovacoes ADD COLUMN teto_chave text, ADD COLUMN teto_periodo date, ADD COLUMN teto_fim timestamptz,
  ADD COLUMN teto_usada_em timestamptz;

-- A compra criada quando alguém aprova o pedido de um agente fica com created_by de quem aprovou; o comprador, para o teto do mês no
-- recebimento, é quem pediu. Vazio (o padrão, e todas as compras de hoje) = quem criou.
ALTER TABLE compras ADD COLUMN comprador_id uuid REFERENCES users(id);
SELECT app_fk_tenant();
CREATE INDEX compras_comprador_idx ON compras (tenant_id, comprador_id) WHERE comprador_id IS NOT NULL;

-- A impressão do documento que um pedido de teto libera (34 bytes; marcador 0x0357). Na compra ela cobre o que decide para quem e
-- quanto vai o dinheiro (loja, fornecedor, total, condição, itens e parcelas) e ignora o que a própria operação muda ao executar
-- (quantidade recebida, custo médio aplicado, ids das linhas regravadas). Nos outros documentos é a mesma da alçada. As impressões de
-- antes (32 e 33 bytes) seguem conferidas como hoje.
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
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_hash_confere(guardado bytea, tipo_alvo text, alvo uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT coalesce(guardado = CASE octet_length(guardado) WHEN 34 THEN app_hash_teto(tipo_alvo,alvo) WHEN 33 THEN app_hash_aprovacao_v2(tipo_alvo,alvo) ELSE app_hash_aprovacao(tipo_alvo,alvo) END, false)
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_hash_confere(guardado bytea, tipo_alvo text, alvo uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT coalesce(guardado = CASE WHEN octet_length(guardado)=33 THEN app_hash_aprovacao_v2(tipo_alvo,alvo) ELSE app_hash_aprovacao(tipo_alvo,alvo) END, false)
$$;
-- +goose StatementEnd
DROP FUNCTION app_hash_teto(text,uuid);
ALTER TABLE compras DROP COLUMN comprador_id;
ALTER TABLE aprovacoes DROP COLUMN teto_chave, DROP COLUMN teto_periodo, DROP COLUMN teto_fim, DROP COLUMN teto_usada_em;
