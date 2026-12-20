package aprovacao

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/perms"
)

// Exportacao prende a autorização a quem pede, à loja e ao conteúdo efetivamente visível.
func (s *Service) Exportacao(ctx context.Context, tx pgx.Tx, hash []byte, linhas int, titulo, motivo string, pedir bool) error {
	p := authctx.Atual(ctx)
	if p.DonoID() == uuid.Nil || p.LojaID == uuid.Nil {
		return apperr.Forbidden("Escolha uma loja para solicitar a exportação.")
	}
	if err := perms.RequireLoja(ctx, tx, p.LojaID); err != nil {
		return err
	}
	if !pedir {
		tag, err := tx.Exec(ctx, `UPDATE aprovacoes SET estado='consumida',consumida_em=now() WHERE id=(SELECT id FROM aprovacoes WHERE tipo='exportacao' AND solicitante_usuario_id=$1 AND loja_id=$2 AND valor=$3 AND hash_alvo=$4 AND estado='aprovada' AND expira_em>now() ORDER BY decidida_em LIMIT 1 FOR UPDATE) AND estado='aprovada'`, p.DonoID(), p.LojaID, linhas, hash)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.ConflictCode(CodigoNecessaria, "Solicite aprovação para exportar este relatório.")
		}
		return nil
	}
	id := uuid.Must(uuid.NewV7())
	_, err := tx.Exec(ctx, `INSERT INTO aprovacoes(id,tenant_id,tipo,alvo_id,loja_id,alvo_descricao,valor,hash_alvo,solicitante_usuario_id,solicitante_nome,solicitante_id,beneficiario_id,motivo_pedido,expira_em,fluxo)
 VALUES($1,app_tenant(),'exportacao',$1,$2,$3,$4,$5,$6,$7,$8,$6,$9,now()+interval '4 hours','{}')`, id, p.LojaID, titulo, linhas, hash, p.DonoID(), p.Nome, p.AtorID(), motivo)
	if err != nil {
		return err
	}
	a, err := obter(ctx, tx, id, false)
	if err != nil {
		return err
	}
	return s.registrar(ctx, tx, a, eventos.AprovacaoSolicitada, "solicitada", map[string]any{"linhas": linhas})
}
