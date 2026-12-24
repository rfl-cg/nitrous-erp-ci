package aprovacao

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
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
 UPDATE aprovacoes a SET fluxo=f,
 beneficiario_id=coalesce((SELECT u.user_id FROM pedidos p JOIN funcionarios u ON u.id=p.vendedor_id WHERE p.id=a.alvo_id AND a.tipo='venda'),solicitante_usuario_id),
 expira_em=now()+make_interval(mins=>coalesce((f->>'expira_min')::int,CASE WHEN tipo='venda' THEN 240 ELSE 1440 END)),
 escalar_em=CASE WHEN f->>'escalar_grupo' IS NOT NULL THEN now()+make_interval(mins=>(f->>'escalar_apos_min')::int) END
 FROM cfg WHERE a.id=cfg.id`, id)
	return err
}

// Atualiza os prazos antes da leitura. O bloqueio é o mesmo usado pelo voto.
func (s *Service) atualizar(ctx context.Context, tx pgx.Tx, alvo, id *uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT id,loja_id,CASE WHEN expira_em<=now() THEN 'expirada'
 WHEN tipo<>'exportacao' AND (fluxo IS NOT NULL OR hash_alvo IS NOT NULL) AND NOT app_hash_confere(hash_alvo,tipo,alvo_id) AND NOT (hash_base IS NOT NULL AND app_hash_confere(hash_base,tipo,alvo_id)) THEN CASE WHEN estado='aprovada' THEN 'invalidada' ELSE 'cancelada' END
 ELSE 'escalada' END FROM aprovacoes WHERE (fluxo IS NOT NULL OR consumida_em IS NULL AND (hash_alvo IS NOT NULL OR expira_em IS NOT NULL)) AND estado IN ('pendente','aprovada')
 AND ($1::uuid IS NULL OR alvo_id=$1) AND ($2::uuid IS NULL OR id=$2)
 AND (expira_em<=now() OR (estado='pendente' AND escalar_em<=now() AND fluxo->>'escalar_grupo' IS NOT NULL) OR
 (($1 IS NOT NULL OR $2 IS NOT NULL) AND tipo<>'exportacao' AND (fluxo IS NOT NULL OR hash_alvo IS NOT NULL) AND NOT app_hash_confere(hash_alvo,tipo,alvo_id) AND NOT (hash_base IS NOT NULL AND app_hash_confere(hash_base,tipo,alvo_id))))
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
			// a nova pendente é do grupo de escalada, com prazo próprio, e não escala de novo; o grupo é avisado como em qualquer pedido novo
			var novo uuid.UUID
			err = tx.QueryRow(ctx, `INSERT INTO aprovacoes(id,tenant_id,loja_id,tipo,alvo_id,alvo_numero,alvo_descricao,valor,desconto,motivo_pedido,solicitante_id,solicitante_nome,solicitante_usuario_id,beneficiario_id,hash_alvo,hash_base,partes,mudancas,fluxo,expira_em,escalada_de,nivel,offline_id,teto_chave,teto_periodo,teto_fim)
 SELECT gen_random_uuid(),tenant_id,loja_id,tipo,alvo_id,alvo_numero,alvo_descricao,valor,desconto,motivo_pedido,solicitante_id,solicitante_nome,solicitante_usuario_id,beneficiario_id,hash_alvo,hash_base,partes,mudancas,
 jsonb_set(fluxo-'escalar_grupo'-'escalar_apos_min','{niveis}',jsonb_build_array(jsonb_build_object('grupo',fluxo->>'escalar_grupo'))),
 least(now()+make_interval(mins=>coalesce((fluxo->>'expira_min')::int,CASE WHEN tipo='venda' THEN 240 ELSE 1440 END)),coalesce(teto_fim,'infinity')),id,1,offline_id,teto_chave,teto_periodo,teto_fim FROM aprovacoes WHERE id=$1 RETURNING id`, m.ID).Scan(&novo)
			if err != nil {
				return err
			}
			a, err := obter(ctx, tx, novo, false)
			if err != nil {
				return err
			}
			if err = s.registrar(ctx, tx, a, eventos.AprovacaoSolicitada, "solicitada", map[string]any{"escalada_de": m.ID}); err != nil {
				return err
			}
		}
	}
	return nil
}

// A pessoa real é conferida novamente dentro da transação que bloqueou a aprovação (app_aprovacao_elegivel, a mesma regra da lista).
// completo diz que o nível juntou os votos que exige (N de M, fluxo.niveis[].necessarios); ultimo, que era o último nível.
func (s *Service) votar(ctx context.Context, tx pgx.Tx, a Aprovacao, aprova bool, codigo, canal string) (completo, ultimo bool, err error) {
	p := authctx.Atual(ctx)
	var permitido, prova bool
	var necessarios int
	err = tx.QueryRow(ctx, `SELECT app_aprovacao_elegivel(id,$2),nivel>=coalesce(jsonb_array_length(fluxo->'niveis'),1),coalesce(valor>(fluxo->>'exige_stepup_acima')::numeric,false),
 greatest(coalesce((fluxo->'niveis'->(nivel-1)->>'necessarios')::int,1),1) FROM aprovacoes WHERE id=$1`, a.ID, p.UserID).Scan(&permitido, &ultimo, &prova, &necessarios)
	if err != nil {
		return false, false, err
	}
	if !permitido {
		return false, false, apperr.Forbidden("Esta aprovação exige outra pessoa habilitada.")
	}
	if prova {
		if s.Prova == nil || codigo == "" {
			return false, false, apperr.Forbidden("Confirme com o código do aplicativo autenticador.")
		}
		if err = s.Prova(ctx, codigo); err != nil {
			return false, false, err
		}
	}
	aparelho := texto.LimitarBytes(authctx.UserAgent(ctx), 80)
	_, err = tx.Exec(ctx, `INSERT INTO aprovacao_votos(aprovacao_id,nivel,usuario_id,aprovado,canal,ip,aparelho) SELECT id,nivel,$2,$3,$4,$5,$6 FROM aprovacoes WHERE id=$1`,
		a.ID, p.UserID, aprova, canal, rede.MascararIP(authctx.IP(ctx)), aparelho)
	if err != nil || !aprova {
		return !aprova, ultimo, err
	}
	var votos int
	err = tx.QueryRow(ctx, `SELECT count(*) FROM aprovacao_votos WHERE aprovacao_id=$1 AND nivel=$2 AND aprovado`, a.ID, a.Nivel).Scan(&votos)
	return votos >= necessarios, ultimo, err
}

// Presencial registra somente o código que efetivamente liberou o pedido, e só com as aprovações v2 ligadas (estrito).
// Uma decisão já consumida não serve de autorização para outra operação.
func Presencial(ctx context.Context, tx pgx.Tx, pedido, gerente uuid.UUID, regras string, estrito bool) error {
	p := authctx.Atual(ctx)
	pediu := solicitante{p.UserID, p.Nome}
	if s, ok := ctx.Value(chaveSolicitante{}).(solicitante); ok {
		pediu = s
	}
	// PERM-13b: o código do gerente também respeita o valor máximo dele
	var quem uuid.UUID
	var loja uuid.UUID
	var total decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(g.user_id,'00000000-0000-0000-0000-000000000000'),p.loja_id,p.total FROM pedidos p JOIN funcionarios g ON g.id=$2 WHERE p.id=$1`,
		pedido, gerente).Scan(&quem, &loja, &total); err != nil && err != pgx.ErrNoRows {
		return err
	}
	// o gerente digita o próprio código: vale o máximo dele
	max, err := (&maximos{}).daPessoa(ctx, tx, quem, loja)
	if err != nil {
		return err
	}
	if quem != uuid.Nil && max != nil && total.GreaterThan(*max) {
		return acimaDoMaximo(total, *max)
	}
	if !estrito {
		return nil // desligado (PERM-14): nada é gravado, idêntico ao comportamento anterior
	}
	var id uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO aprovacoes(id,tenant_id,loja_id,tipo,alvo_id,alvo_numero,valor,estado,motivo_pedido,solicitante_id,solicitante_usuario_id,solicitante_nome,decisor_id,decisor_nome,gerente_id,decidida_em,consumida_em,canal_decisao,hash_alvo)
 SELECT gen_random_uuid(),app_tenant(),p.loja_id,'venda',p.id,coalesce(p.numero_venda,p.numero_orcamento),p.total,'consumida',$5,$3,$3,$4,g.user_id,g.nome,g.id,now(),now(),'presencial',app_hash_aprovacao_v2('venda',p.id)
 FROM pedidos p JOIN funcionarios g ON g.id=$2 AND g.ativo AND g.deleted_at IS NULL LEFT JOIN funcionarios v ON v.id=p.vendedor_id
 WHERE p.id=$1 AND (NOT $6 OR (g.user_id IS DISTINCT FROM $3 AND g.id IS DISTINCT FROM p.vendedor_id
 AND NOT EXISTS(SELECT FROM aprovacao_substitutos s WHERE s.tipo='venda' AND s.usuario_id=g.user_id AND s.titular_id IN ($3,v.user_id) AND now()>=inicio AND now()<fim)
 AND NOT `+sqlAcimaDaProva+`
)) RETURNING id`, pedido, gerente, pediu.usuario, pediu.nome, regras, estrito).Scan(&id)
	if err == pgx.ErrNoRows {
		return apperr.Forbidden("Esta liberação exige aprovação por outra pessoa habilitada no aplicativo.")
	}
	if err != nil {
		return err
	}
	return audit.Log(ctx, tx, "aprovacao", id, "presencial", map[string]any{"gerente_id": gerente, "pedido_id": pedido, "regras": regras})
}
