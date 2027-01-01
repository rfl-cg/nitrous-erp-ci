package marketing

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

func listarCampanhasROI(ctx context.Context, tx pgx.Tx, f FiltroCampanhasROI) (out httpapi.Page[CampanhaROIResumo], err error) {
	jan := paginaJanela(f.ListParams)
	out.Page, out.PerPage = jan.Page, jan.Per
	const where = ` FROM roi_campanhas WHERE ($1='' OR strpos(lower(nome),lower($1))>0 OR strpos(lower(canal),lower($1))>0)
		AND ($2='' OR ativo=($2='sim'))`
	if err = tx.QueryRow(ctx, "SELECT count(*)"+where, f.Q, f.Ativo).Scan(&out.Total); err != nil {
		return
	}
	coluna := map[string]string{"canal": "canal", "inicio": "inicio", "fim": "fim"}[f.Sort]
	if coluna == "" {
		coluna = "nome"
	}
	ordem := " " + db.DirecaoDe(f.Order)
	limite, argsJ := jan.SQLParam(3)
	out.Items, err = coletar[CampanhaROIResumo](ctx, tx, `SELECT id,nome,canal,inicio::text,fim::text,ativo`+where+
		" ORDER BY "+coluna+ordem+",id"+limite, append([]any{f.Q, f.Ativo}, argsJ...)...)
	return
}

func lerCampanhaROI(ctx context.Context, tx pgx.Tx, id uuid.UUID) (out CampanhaROIDetalhe, err error) {
	out.ID = id
	err = tx.QueryRow(ctx, `SELECT nome,canal,inicio::text,fim::text,ativo,observacoes,email_campanha_id,versao
		FROM roi_campanhas WHERE id=$1`, id).Scan(&out.Nome, &out.Canal, &out.Inicio, &out.Fim, &out.Ativo, &out.Observacoes, &out.EmailCampanhaID, &out.Versao)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, apperr.NotFound("Campanha")
	}
	if err != nil {
		return
	}
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return out, err
	}
	out.Custos, err = coletar[CustoCampanhaROI](ctx, tx, `SELECT c.data::text,c.descricao,CASE WHEN $2 AND NOT (l.loja_id=ANY($3)) THEN '' ELSE coalesce(c.valor,l.valor,0)::text END,
		CASE WHEN $2 AND NOT (l.loja_id=ANY($3)) THEN NULL ELSE c.lancamento_id END,
		coalesce($2 AND NOT (l.loja_id=ANY($3)),false)
		FROM roi_campanha_custos c LEFT JOIN lancamentos l ON l.id=c.lancamento_id
		WHERE c.campanha_id=$1 ORDER BY c.data,c.id`, id, restrito, lojas)
	return
}

func gravarCampanhaROI(ctx context.Context, tx pgx.Tx, id uuid.UUID, in CampanhaROIInput, inicio, fim time.Time, datas []time.Time) (uuid.UUID, error) {
	if id == uuid.Nil {
		err := tx.QueryRow(ctx, `INSERT INTO roi_campanhas(nome,canal,inicio,fim,ativo,observacoes,email_campanha_id)
			VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
			in.Nome, in.Canal, inicio, fim, in.Ativo, in.Observacoes, in.EmailCampanhaID).Scan(&id)
		if err != nil {
			return id, err
		}
	} else {
		var versao int
		err := tx.QueryRow(ctx, "SELECT versao FROM roi_campanhas WHERE id=$1 FOR UPDATE", id).Scan(&versao)
		if errors.Is(err, pgx.ErrNoRows) {
			return id, apperr.NotFound("Campanha")
		}
		if err != nil {
			return id, err
		}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return id, err
		}
		if restrito {
			var inacessivel bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM roi_campanha_custos c
				JOIN lancamentos l ON l.id=c.lancamento_id WHERE c.campanha_id=$1 AND NOT (l.loja_id=ANY($2)))`,
				id, lojas).Scan(&inacessivel); err != nil {
				return id, err
			}
			if inacessivel {
				return id, apperr.Forbidden("A campanha tem um custo vinculado a uma loja fora do seu acesso.")
			}
		}
		if versao != in.Versao {
			return id, apperr.Conflict("A campanha foi alterada. Recarregue a página antes de salvar.")
		}
		if _, err := tx.Exec(ctx, `UPDATE roi_campanhas SET nome=$2,canal=$3,inicio=$4,fim=$5,ativo=$6,
			observacoes=$7,email_campanha_id=$8,versao=versao+1 WHERE id=$1`,
			id, in.Nome, in.Canal, inicio, fim, in.Ativo, in.Observacoes, in.EmailCampanhaID); err != nil {
			return id, err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM roi_campanha_custos WHERE campanha_id=$1", id); err != nil {
			return id, err
		}
	}
	for i, custo := range in.Custos {
		var valor *string
		if custo.LancamentoID == nil {
			valor = &custo.Valor
		}
		if _, err := tx.Exec(ctx, `INSERT INTO roi_campanha_custos(campanha_id,data,descricao,valor,lancamento_id)
			VALUES($1,$2,$3,$4::text::numeric,$5)`, id, datas[i], custo.Descricao, valor, custo.LancamentoID); err != nil {
			return id, err
		}
	}
	return id, nil
}
