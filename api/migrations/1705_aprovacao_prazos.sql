-- +goose Up
-- PERM-13/15/18: elegibilidade num só lugar (voto e lista), descoberta das empresas com prazo vencido (rotina),
-- um único pedido aberto de exportação por pessoa/loja/conteúdo e o interruptor (desligado) dos links por mensagem.
-- +goose StatementBegin
CREATE FUNCTION app_aprovacao_elegivel(ap uuid, usr uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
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
-- +goose StatementBegin
CREATE FUNCTION app_aprovacoes_vencidas(agora timestamptz) RETURNS SETOF uuid
LANGUAGE sql SECURITY DEFINER STABLE SET search_path=pg_catalog,public AS $$
 SELECT DISTINCT tenant_id FROM aprovacoes WHERE fluxo IS NOT NULL AND estado IN ('pendente','aprovada') AND (expira_em<=agora OR (estado='pendente' AND escalar_em<=agora))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_aprovacoes_vencidas(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_aprovacoes_vencidas(timestamptz) TO nitrous_sys;
CREATE UNIQUE INDEX aprovacoes_exportacao_aberta ON aprovacoes(tenant_id,solicitante_usuario_id,loja_id,hash_alvo) WHERE tipo='exportacao' AND estado IN ('pendente','aprovada');
ALTER TABLE acesso_config ADD COLUMN aprovacao_links boolean NOT NULL DEFAULT false;
-- +goose Down
ALTER TABLE acesso_config DROP COLUMN aprovacao_links;
DROP INDEX aprovacoes_exportacao_aberta;
DROP FUNCTION app_aprovacoes_vencidas(timestamptz);
DROP FUNCTION app_aprovacao_elegivel(uuid,uuid);
