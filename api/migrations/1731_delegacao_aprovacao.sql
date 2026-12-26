-- +goose Up
-- PERM-25 / §12.7 item 3: quem recebeu delegação do solicitante ou do beneficiário, vigente durante o pedido, não decide esse pedido.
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
-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_aprovacao_elegivel(ap uuid, usr uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 WITH a AS (SELECT *,coalesce(fluxo->'niveis'->(nivel-1),CASE WHEN fluxo->'niveis' IS NULL THEN '{"permissao":true}'::jsonb ELSE '{}'::jsonb END) n FROM aprovacoes WHERE id=ap)
 SELECT coalesce((SELECT a.beneficiario_id IS DISTINCT FROM usr AND a.solicitante_usuario_id IS DISTINCT FROM usr
 AND NOT EXISTS(SELECT FROM aprovacao_substitutos s WHERE s.usuario_id=usr AND s.titular_id IN (a.solicitante_usuario_id,a.beneficiario_id) AND s.tipo=a.tipo AND s.inicio<=now() AND s.fim>a.solicitada_em)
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
