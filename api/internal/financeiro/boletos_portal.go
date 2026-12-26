package financeiro

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
)

// Boletos do portal do cliente (CLI-01). Sem permissão de usuário: o portal já provou quem é o cliente pelo link, e aqui só sai
// boleto cuja conta a receber é dele.

// BoletosEmAbertoDoCliente lista os boletos ainda por pagar de um cliente (mais antigo primeiro), pela transação da empresa.
func BoletosEmAbertoDoCliente(ctx context.Context, tx pgx.Tx, pessoaID uuid.UUID) ([]BoletoResumo, error) {
	rows, err := tx.Query(ctx, boletoSelect+` WHERE l.pessoa_id = $1 AND b.situacao IN ('nao_enviado','enviado') AND l.data_baixa IS NULL
		ORDER BY b.vencimento, b.id LIMIT 101`, pessoaID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, lerBoleto)
	return db.TetoLista(ctx, "boletos-portal", out, 100), err
}

// BoletoAbertoDoCliente devolve o boleto para imprimir, só se ele for do cliente e ainda estiver por pagar. Qualquer outro
// caso é «não encontrado» (não revela que o boleto existe).
func BoletoAbertoDoCliente(ctx context.Context, tx pgx.Tx, pessoaID, id uuid.UUID) (BoletoDetalhe, error) {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM boletos b JOIN lancamentos l ON l.id = b.lancamento_id
		WHERE b.id = $1 AND l.pessoa_id = $2 AND b.situacao IN ('nao_enviado','enviado') AND l.data_baixa IS NULL)`, id, pessoaID).Scan(&ok); err != nil {
		return BoletoDetalhe{}, err
	}
	if !ok {
		return BoletoDetalhe{}, apperr.NotFound("Boleto")
	}
	var out BoletoDetalhe
	err := detalheBoleto(ctx, tx, id, &out)
	return out, err
}
