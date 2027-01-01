package estoque

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/br"
)

// origemDaCompra é a compra como o financeiro a recebe: o que o lançamento cria.
func origemDaCompra(c Compra) financeiro.Origem {
	data := br.DataISOOu(c.DataEmissao, time.Now())
	forn := c.FornecedorID
	o := financeiro.Origem{Tipo: financeiro.Pagar, Origem: "compra", ID: c.ID, LojaID: c.LojaID, Rotulo: fmt.Sprintf("A compra nº %d", c.Numero),
		PessoaID: &forn, Data: data, CentroCustoID: c.CentroCustoID, NFe: c.NFeNumero}
	for _, pc := range c.Parcelas {
		venc, ok := br.DataISO(pc.Vencimento)
		if !ok {
			continue
		}
		val, _ := decimal.NewFromString(pc.Valor)
		po := financeiro.ParcelaOrigem{Vencimento: venc, Valor: val, Modalidade: pc.Forma}
		po.DescontoPct, po.DescontoAte = financeiro.DescontoAntecipacaoDe(pc.DescontoPct, pc.DescontoAte) // OE-11
		o.Parcelas = append(o.Parcelas, po)
	}
	return o
}

// sincronizarFinanceiro faz o financeiro refletir a compra: enquanto a situação lança financeiro, cada parcela vira uma conta
// a pagar; ao sair da situação, editar ou excluir, elas são estornadas (bloqueia se alguém já baixou). A forma da parcela é um
// texto (boleto, pix...) e vira a primeira forma de pagamento ativa daquela modalidade.
func sincronizarFinanceiro(ctx context.Context, tx pgx.Tx, c Compra, deve bool) error {
	_, err := financeiro.SincronizarOrigem(ctx, tx, origemDaCompra(c), deve)
	return err
}
