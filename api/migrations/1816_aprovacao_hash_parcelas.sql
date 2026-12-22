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

-- PERM-13b: o critério de quem atende o nível atual vira função própria, para o valor máximo saber se a pessoa decide por conta própria
-- ou só no lugar de um titular. app_aprovacao_elegivel passa a usá-la (mesmas regras de antes).
-- +goose StatementBegin
CREATE FUNCTION app_aprovacao_nivel_atende(ap uuid, quem uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 WITH a AS (SELECT *,coalesce(fluxo->'niveis'->(nivel-1),CASE WHEN fluxo->'niveis' IS NULL THEN '{"permissao":true}'::jsonb ELSE '{}'::jsonb END) n FROM aprovacoes WHERE id=ap)
 SELECT EXISTS(SELECT FROM a JOIN users ON users.id=quem AND users.ativo WHERE
 a.n->>'permissao'='true' OR a.n->>'pessoa'=quem::text OR a.n->>'grupo'=users.grupo_id::text OR
 (a.n->>'supervisor'='true' AND EXISTS(SELECT FROM equipe_membros m JOIN equipes_fecho f ON f.descendente_id=m.equipe_id JOIN equipe_membros sup ON sup.equipe_id=f.ancestral_id JOIN equipes e ON e.id=sup.equipe_id
 WHERE m.usuario_id=a.beneficiario_id AND sup.usuario_id=quem AND sup.papel='supervisor' AND e.ativa AND (e.loja_id IS NULL OR e.loja_id=a.loja_id)
 AND current_date BETWEEN coalesce(m.desde,current_date) AND coalesce(m.ate,current_date) AND current_date BETWEEN coalesce(sup.desde,current_date) AND coalesce(sup.ate,current_date)))
)
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_aprovacao_elegivel(ap uuid, usr uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 WITH a AS (SELECT *,coalesce(fluxo->'niveis'->(nivel-1),CASE WHEN fluxo->'niveis' IS NULL THEN '{"permissao":true}'::jsonb ELSE '{}'::jsonb END) n FROM aprovacoes WHERE id=ap)
 SELECT coalesce((SELECT a.beneficiario_id IS DISTINCT FROM usr AND a.solicitante_usuario_id IS DISTINCT FROM usr
 AND NOT EXISTS(SELECT FROM aprovacao_substitutos s WHERE s.usuario_id=usr AND s.titular_id IN (a.solicitante_usuario_id,a.beneficiario_id) AND s.tipo=a.tipo AND s.inicio<=now() AND s.fim>a.solicitada_em)
 AND NOT EXISTS(SELECT FROM delegacoes d WHERE d.para_usuario_id=usr AND d.de_usuario_id IN (a.solicitante_usuario_id,a.beneficiario_id) AND d.inicio<=now() AND coalesce(d.revogada_em,'infinity')>a.solicitada_em AND d.fim>a.solicitada_em)
 AND NOT EXISTS(SELECT FROM aprovacao_votos v WHERE v.aprovacao_id=a.id AND v.usuario_id=usr)
 AND NOT EXISTS(SELECT FROM audit_log l WHERE l.entidade_id=a.alvo_id AND l.ator_id=usr AND l.created_at>=a.solicitada_em AND l.acao NOT LIKE 'aprovacao_%')
 AND (a.n->>'maximo' IS NULL OR a.valor<=(a.n->>'maximo')::numeric)
 AND EXISTS(SELECT FROM (SELECT usr AS c UNION SELECT s.titular_id FROM aprovacao_substitutos s WHERE s.usuario_id=usr AND s.tipo=a.tipo AND now()>=s.inicio AND now()<s.fim AND NOT s.delegacao) cand
 JOIN users ON users.id=cand.c AND users.ativo
 WHERE app_aprovacao_nivel_atende(a.id,cand.c))
 FROM a),false)
$$;
-- +goose StatementEnd

-- A tela em que se decide o pedido: a do documento quando ela tem a caixa de aprovação; senão a fila de aprovações, que decide na linha.
-- +goose StatementBegin
CREATE FUNCTION app_aprovacao_rota(tipo_alvo text, alvo uuid) RETURNS text LANGUAGE sql STABLE AS $$
 SELECT CASE
  WHEN tipo_alvo='venda' THEN CASE WHEN (SELECT etapa FROM pedidos WHERE id=alvo)='orcamento' THEN '/orcamentos/' ELSE '/vendas/' END || alvo::text
  WHEN tipo_alvo='compra' THEN '/estoque/compras-' || CASE WHEN (SELECT tipo FROM compras WHERE id=alvo)='servico' THEN 'servicos' ELSE 'produtos' END || '/' || alvo::text || '/editar'
  WHEN tipo_alvo='pagamento' AND EXISTS(SELECT FROM lancamentos WHERE id=alvo AND tipo='pagar') THEN '/financeiro/contas-a-pagar/' || alvo::text
  ELSE '/configuracoes/aprovacoes-mcp' END
$$;
-- +goose StatementEnd

-- +goose Down
UPDATE aprovacoes SET estado='cancelada' WHERE octet_length(hash_alvo)=33 AND estado IN ('pendente','aprovada');
DROP FUNCTION app_hash_confere(bytea,text,uuid), app_hash_aprovacao_v2(text,uuid);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_aprovacao_elegivel(ap uuid, usr uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 WITH a AS (SELECT *,coalesce(fluxo->'niveis'->(nivel-1),CASE WHEN fluxo->'niveis' IS NULL THEN '{"permissao":true}'::jsonb ELSE '{}'::jsonb END) n FROM aprovacoes WHERE id=ap)
 SELECT coalesce((SELECT a.beneficiario_id IS DISTINCT FROM usr AND a.solicitante_usuario_id IS DISTINCT FROM usr
 AND NOT EXISTS(SELECT FROM aprovacao_substitutos s WHERE s.usuario_id=usr AND s.titular_id IN (a.solicitante_usuario_id,a.beneficiario_id) AND s.tipo=a.tipo AND s.inicio<=now() AND s.fim>a.solicitada_em)
 AND NOT EXISTS(SELECT FROM delegacoes d WHERE d.para_usuario_id=usr AND d.de_usuario_id IN (a.solicitante_usuario_id,a.beneficiario_id) AND d.inicio<=now() AND coalesce(d.revogada_em,'infinity')>a.solicitada_em AND d.fim>a.solicitada_em)
 AND NOT EXISTS(SELECT FROM aprovacao_votos v WHERE v.aprovacao_id=a.id AND v.usuario_id=usr)
 AND NOT EXISTS(SELECT FROM audit_log l WHERE l.entidade_id=a.alvo_id AND l.ator_id=usr AND l.created_at>=a.solicitada_em AND l.acao NOT LIKE 'aprovacao_%')
 AND (a.n->>'maximo' IS NULL OR a.valor<=(a.n->>'maximo')::numeric)
 AND EXISTS(SELECT FROM (SELECT usr AS c UNION SELECT s.titular_id FROM aprovacao_substitutos s WHERE s.usuario_id=usr AND s.tipo=a.tipo AND now()>=s.inicio AND now()<s.fim AND NOT s.delegacao) cand
 JOIN users ON users.id=cand.c AND users.ativo WHERE
 a.n->>'permissao'='true' OR a.n->>'pessoa'=cand.c::text OR a.n->>'grupo'=users.grupo_id::text OR
 (a.n->>'supervisor'='true' AND EXISTS(SELECT FROM equipe_membros m JOIN equipes_fecho f ON f.descendente_id=m.equipe_id JOIN equipe_membros sup ON sup.equipe_id=f.ancestral_id JOIN equipes e ON e.id=sup.equipe_id
 WHERE m.usuario_id=a.beneficiario_id AND sup.usuario_id=cand.c AND sup.papel='supervisor' AND e.ativa AND (e.loja_id IS NULL OR e.loja_id=a.loja_id)
 AND current_date BETWEEN coalesce(m.desde,current_date) AND coalesce(m.ate,current_date) AND current_date BETWEEN coalesce(sup.desde,current_date) AND coalesce(sup.ate,current_date))))
 FROM a),false)
$$;
-- +goose StatementEnd
DROP FUNCTION app_aprovacao_nivel_atende(uuid,uuid), app_aprovacao_rota(text,uuid);
