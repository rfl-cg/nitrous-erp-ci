-- +goose Up
-- PERM-13b: a impressão digital da venda passa a cobrir a condição de pagamento e as parcelas. As aprovações já abertas guardam a impressão
-- antiga (32 bytes) e continuam conferidas pela regra antiga; as novas de venda têm 33 bytes (marcador 0x02). app_hash_aprovacao não muda,
-- para a versão anterior do servidor seguir funcionando durante o deploy.
-- +goose StatementBegin
CREATE FUNCTION app_hash_aprovacao_v2(tipo_alvo text, alvo uuid) RETURNS bytea LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN tipo_alvo<>'venda' THEN app_hash_aprovacao(tipo_alvo,alvo) ELSE
 (SELECT '\x02'::bytea || sha256(app_hash_aprovacao(tipo_alvo,alvo) || convert_to(jsonb_build_array(p.condicao,p.condicao_pagamento_id,
 (SELECT jsonb_agg(jsonb_build_array(q.numero,q.vencimento,q.valor,q.forma_id,q.desconto_pct,q.desconto_ate) ORDER BY q.numero)
 FROM pedido_parcelas q WHERE q.pedido_id=p.id))::text,'UTF8'))
 FROM pedidos p WHERE p.id=alvo AND p.deleted_at IS NULL) END
$$;
-- +goose StatementEnd
-- Confere a impressão guardada, pela regra em que ela foi feita.
-- +goose StatementBegin
CREATE FUNCTION app_hash_confere(guardado bytea, tipo_alvo text, alvo uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT coalesce(guardado = CASE WHEN octet_length(guardado)=33 THEN app_hash_aprovacao_v2(tipo_alvo,alvo) ELSE app_hash_aprovacao(tipo_alvo,alvo) END, false)
$$;
-- +goose StatementEnd

-- +goose Down
UPDATE aprovacoes SET estado='cancelada' WHERE octet_length(hash_alvo)=33 AND estado IN ('pendente','aprovada');
DROP FUNCTION app_hash_confere(bytea,text,uuid), app_hash_aprovacao_v2(text,uuid);
