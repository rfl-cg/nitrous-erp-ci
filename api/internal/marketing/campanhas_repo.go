package marketing

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

const colunasCampanha = `id,nome,situacao,assunto,pre_cabecalho,remetente_nome,responder_para,loja_id,condicoes,combinar,blocos,
	agendada_para,iniciada_em,concluida_em,pausa_motivo,criado_em,versao`

func lerCampanha(row pgx.Row) (c CampanhaMarketing, err error) {
	err = row.Scan(&c.ID, &c.Nome, &c.Situacao, &c.Assunto, &c.PreCabecalho, &c.RemetenteNome, &c.ResponderPara,
		&c.LojaID, &c.Condicoes, &c.Combinar, &c.Blocos, &c.AgendadaPara, &c.IniciadaEm, &c.ConcluidaEm, &c.PausaMotivo, &c.CriadoEm, &c.Versao)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperr.NotFound("Promoção")
	}
	return
}

func campanhaPorID(ctx context.Context, tx pgx.Tx, id uuid.UUID) (CampanhaMarketing, error) {
	return lerCampanha(tx.QueryRow(ctx, "SELECT "+colunasCampanha+" FROM mk_campanhas WHERE id=$1", id))
}
