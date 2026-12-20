package aprovacao

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
)

func Ativa(ctx context.Context, t Tipo) bool {
	ch := chavesAlcada[t]
	m := authctx.Atual(ctx).AcessoModos
	return acesso.ModoDoLimite(m, ch.valor) == acesso.ModoAtivo || ch.desconto != "" && acesso.ModoDoLimite(m, ch.desconto) == acesso.ModoAtivo
}

func iniciar(ctx context.Context, tx pgx.Tx, id uuid.UUID, t Tipo) error {
	if !Ativa(ctx, t) {
		return nil
	}
	_, err := tx.Exec(ctx, `WITH cfg AS (SELECT a.id,coalesce((SELECT r.fluxo FROM alcada_regras r WHERE r.tipo=a.tipo AND (r.loja_id IS NULL OR r.loja_id=a.loja_id) ORDER BY loja_id NULLS LAST LIMIT 1),'{}') f FROM aprovacoes a WHERE a.id=$1)
 UPDATE aprovacoes a SET fluxo=f,hash_alvo=app_hash_aprovacao(tipo,alvo_id),
 beneficiario_id=coalesce((SELECT u.user_id FROM pedidos p JOIN funcionarios u ON u.id=p.vendedor_id WHERE p.id=a.alvo_id AND a.tipo='venda'),solicitante_usuario_id),
 expira_em=now()+make_interval(mins=>coalesce((f->>'expira_min')::int,CASE WHEN tipo='venda' THEN 240 ELSE 1440 END)),
 escalar_em=now()+make_interval(mins=>(f->>'escalar_apos_min')::int)
 FROM cfg WHERE a.id=cfg.id`, id)
	return err
}

// Atualiza os prazos antes da leitura. O bloqueio é o mesmo usado pelo voto.
func atualizar(ctx context.Context, tx pgx.Tx, alvo, id *uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT id,loja_id,CASE WHEN expira_em<=now() THEN 'expirada'
 WHEN tipo<>'exportacao' AND hash_alvo IS DISTINCT FROM app_hash_aprovacao(tipo,alvo_id) THEN CASE WHEN estado='aprovada' THEN 'invalidada' ELSE 'cancelada' END
 ELSE 'escalada' END FROM aprovacoes WHERE fluxo IS NOT NULL AND estado IN ('pendente','aprovada')
 AND ($1::uuid IS NULL OR alvo_id=$1) AND ($2::uuid IS NULL OR id=$2)
 AND (expira_em<=now() OR (estado='pendente' AND escalar_em<=now()) OR
 (($1 IS NOT NULL OR $2 IS NOT NULL) AND tipo<>'exportacao' AND hash_alvo IS DISTINCT FROM app_hash_aprovacao(tipo,alvo_id)))
 ORDER BY id FOR UPDATE`, alvo, id)
	if err != nil {
		return err
	}
	type mudanca struct {
		ID     uuid.UUID
		LojaID *uuid.UUID
		Estado string
	}
	ms, err := pgx.CollectRows(rows, pgx.RowToStructByPos[mudanca])
	if err != nil {
		return err
	}
	for _, m := range ms {
		if _, err = tx.Exec(ctx, `UPDATE aprovacoes SET estado=$2 WHERE id=$1`, m.ID, m.Estado); err != nil {
			return err
		}
		if err = audit.Log(ctx, tx, "aprovacao", m.ID, m.Estado, nil); err != nil {
			return err
		}
		if err = eventos.PublicarNaLoja(ctx, tx, "aprovacao."+m.Estado, m.ID, m.LojaID, map[string]any{"id": m.ID}); err != nil {
			return err
		}
		if m.Estado == "escalada" {
			_, err = tx.Exec(ctx, `INSERT INTO aprovacoes(id,tenant_id,loja_id,tipo,alvo_id,alvo_numero,alvo_descricao,valor,desconto,motivo_pedido,solicitante_id,solicitante_nome,solicitante_usuario_id,beneficiario_id,hash_alvo,fluxo,expira_em,escalada_de,nivel)
 SELECT gen_random_uuid(),tenant_id,loja_id,tipo,alvo_id,alvo_numero,alvo_descricao,valor,desconto,motivo_pedido,solicitante_id,solicitante_nome,solicitante_usuario_id,beneficiario_id,hash_alvo,
 jsonb_set(fluxo,'{niveis}',jsonb_build_array(jsonb_build_object('grupo',fluxo->>'escalar_grupo'))),expira_em,id,1 FROM aprovacoes WHERE id=$1`, m.ID)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// A pessoa real é conferida novamente dentro da transação que bloqueou a aprovação.
func (s *Service) votar(ctx context.Context, tx pgx.Tx, a Aprovacao, aprova bool, codigo, canal string) (bool, error) {
	p := authctx.Atual(ctx)
	var permitido, ultimo, prova bool
	err := tx.QueryRow(ctx, `WITH pedido AS (SELECT *,coalesce(fluxo->'niveis'->(nivel-1),CASE WHEN fluxo->'niveis' IS NULL THEN '{"permissao":true}'::jsonb ELSE '{}' END) n FROM aprovacoes WHERE id=$1),
 candidatos AS (SELECT $2::uuid u UNION SELECT titular_id FROM aprovacao_substitutos s,pedido a WHERE s.usuario_id=$2 AND s.tipo=a.tipo AND now()>=inicio AND now()<fim AND NOT delegacao)
 SELECT a.beneficiario_id IS DISTINCT FROM $2 AND a.solicitante_usuario_id IS DISTINCT FROM $2
 AND NOT EXISTS(SELECT FROM aprovacao_substitutos s WHERE s.usuario_id=$2 AND s.titular_id IN (a.solicitante_usuario_id,a.beneficiario_id) AND s.tipo=a.tipo AND inicio<=now() AND fim>a.solicitada_em)
 AND NOT EXISTS(SELECT FROM aprovacao_votos WHERE aprovacao_id=a.id AND usuario_id=$2)
 AND NOT EXISTS(SELECT FROM audit_log WHERE entidade_id=a.alvo_id AND ator_id=$2 AND created_at>=a.solicitada_em AND acao NOT LIKE 'aprovacao_%')
 AND (n->>'maximo' IS NULL OR valor<=(n->>'maximo')::numeric)
 AND EXISTS(SELECT FROM candidatos JOIN users ON users.id=u AND users.ativo WHERE
 n->>'permissao'='true' OR n->>'pessoa'=u::text OR n->>'grupo'=users.grupo_id::text OR
 (n->>'supervisor'='true' AND EXISTS(SELECT FROM equipe_membros m JOIN equipes_fecho f ON f.descendente_id=m.equipe_id JOIN equipe_membros sup ON sup.equipe_id=f.ancestral_id JOIN equipes e ON e.id=sup.equipe_id
 WHERE m.usuario_id=a.beneficiario_id AND sup.usuario_id=u AND sup.papel='supervisor' AND e.ativa AND (e.loja_id IS NULL OR e.loja_id=a.loja_id)
 AND current_date BETWEEN coalesce(m.desde,current_date) AND coalesce(m.ate,current_date) AND current_date BETWEEN coalesce(sup.desde,current_date) AND coalesce(sup.ate,current_date)))),
 nivel>=coalesce(jsonb_array_length(fluxo->'niveis'),1),coalesce(valor>(fluxo->>'exige_stepup_acima')::numeric,false) FROM pedido a`, a.ID, p.UserID).Scan(&permitido, &ultimo, &prova)
	if err != nil {
		return false, err
	}
	if !permitido {
		return false, apperr.Forbidden("Esta aprovação exige outra pessoa habilitada.")
	}
	if prova {
		if s.Prova == nil || codigo == "" {
			return false, apperr.Forbidden("Confirme com o código do aplicativo autenticador.")
		}
		if err = s.Prova(ctx, codigo); err != nil {
			return false, err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO aprovacao_votos(aprovacao_id,nivel,usuario_id,aprovado,canal) SELECT id,nivel,$2,$3,$4 FROM aprovacoes WHERE id=$1`, a.ID, p.UserID, aprova, canal)
	return ultimo, err
}

// Presencial registra somente o código que efetivamente liberou o pedido.
// Uma decisão já consumida não serve de autorização para outra operação.
func Presencial(ctx context.Context, tx pgx.Tx, pedido, gerente uuid.UUID, regras string) error {
	p := authctx.Atual(ctx)
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO aprovacoes(id,tenant_id,loja_id,tipo,alvo_id,alvo_numero,valor,estado,motivo_pedido,solicitante_id,solicitante_usuario_id,solicitante_nome,decisor_id,decisor_nome,gerente_id,decidida_em,consumida_em,canal_decisao,hash_alvo)
 SELECT gen_random_uuid(),app_tenant(),p.loja_id,'venda',p.id,coalesce(p.numero_venda,p.numero_orcamento),p.total,'consumida',$5,$3,$3,$4,g.user_id,g.nome,g.id,now(),now(),'presencial',app_hash_aprovacao('venda',p.id)
 FROM pedidos p JOIN funcionarios g ON g.id=$2 AND g.ativo AND g.deleted_at IS NULL LEFT JOIN funcionarios v ON v.id=p.vendedor_id
 WHERE p.id=$1 AND g.user_id IS DISTINCT FROM $3 AND g.id IS DISTINCT FROM p.vendedor_id
 AND NOT EXISTS(SELECT FROM aprovacao_substitutos s WHERE s.tipo='venda' AND s.usuario_id=g.user_id AND s.titular_id IN ($3,v.user_id) AND now()>=inicio AND now()<fim)
 AND NOT EXISTS(SELECT FROM alcada_regras r WHERE r.ativo AND r.tipo='venda' AND (r.loja_id IS NULL OR r.loja_id=p.loja_id) AND p.total>(r.fluxo->>'exige_stepup_acima')::numeric)
 RETURNING id`, pedido, gerente, p.UserID, p.Nome, regras).Scan(&id)
	if err == pgx.ErrNoRows {
		return apperr.Forbidden("Esta liberação exige aprovação por outra pessoa habilitada no aplicativo.")
	}
	if err != nil {
		return err
	}
	return audit.Log(ctx, tx, "aprovacao", id, "presencial", map[string]any{"gerente_id": gerente, "pedido_id": pedido, "regras": regras})
}
