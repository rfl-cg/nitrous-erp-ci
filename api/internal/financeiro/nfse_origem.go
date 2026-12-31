package financeiro

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// OrigemNFSe diz de onde vem uma conta a receber, para quem vai emitir a nota de serviço dela (fiscal/notasservico).
// Só informa: quem cria o rascunho da NFS-e é o service fiscal, o mesmo que a venda usa.
type OrigemNFSe struct {
	LancamentoID uuid.UUID  `json:"lancamento_id"`
	Numero       int64      `json:"numero"`
	LojaID       uuid.UUID  `json:"loja_id"`
	PedidoID     *uuid.UUID `json:"pedido_id" doc:"A venda de onde vem o recebimento; vazio: recebimento avulso (a nota é aberta com os dados do recebimento)"`
	NFSe         string     `json:"nfse" doc:"Número da NFS-e já anotado no recebimento"`
	TomadorID    *uuid.UUID `json:"tomador_id"`
	Valor        string     `json:"valor"`
	Descricao    string     `json:"descricao"`
	Competencia  string     `json:"competencia"`
}

// OrigemNFSeTx lê a origem do recebimento na transação de quem chama (o fiscal trava e cria o rascunho na mesma transação).
// A permissão é do financeiro (ver contas a receber); a do Fiscal quem confere é o service fiscal.
func (s *Service) OrigemNFSeTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (OrigemNFSe, error) {
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return OrigemNFSe{}, err
	}
	x, err := carregar(ctx, tx, Receber, id, false)
	if err != nil {
		return OrigemNFSe{}, err
	}
	if x.CanceladoEm != nil {
		return OrigemNFSe{}, apperr.InvalidMsg("Este recebimento está cancelado; não é possível emitir nota de serviço dele.")
	}
	o := OrigemNFSe{LancamentoID: x.ID, Numero: x.Numero, LojaID: x.LojaID, NFSe: strings.TrimSpace(x.NFSe),
		Valor: num.S2(x.total()), Descricao: x.Descricao, Competencia: x.Competencia.Format("2006-01-02")}
	if x.Origem == "venda" && x.OrigemID != nil {
		o.PedidoID = x.OrigemID
	}
	o.TomadorID = x.PessoaID
	return o, nil
}
