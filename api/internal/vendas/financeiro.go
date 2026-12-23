package vendas

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// sincronizarFinanceiro faz o financeiro refletir a venda (como lancarEstoque faz com o estoque): enquanto a situação lança
// financeiro, cada parcela vira uma conta a receber; ao sair da situação, editar ou excluir, elas são estornadas, a não ser
// que alguém já tenha baixado (aí a venda fica bloqueada, com a mensagem do financeiro). Devolve o aviso do limite de crédito.
// «anteriores» são as parcelas antes de uma edição (nil nas outras chamadas): a que perdeu o plano de contas volta ao padrão.
func sincronizarFinanceiro(ctx context.Context, tx pgx.Tx, p Pedido, deve bool, anteriores ...ParcelaPedido) (string, error) {
	if p.Etapa != Venda {
		return "", nil
	}
	if err := sincronizarPontos(ctx, tx, p, deve); err != nil { // FID-01
		return "", err
	}
	data, ok := br.DataISO(p.DataVenda)
	if !ok {
		data = br.HojeData()
	}
	o := financeiro.Origem{Tipo: financeiro.Receber, Origem: "venda", ID: p.ID, LojaID: p.LojaID, Rotulo: fmt.Sprintf("A venda nº %d", p.Numero()),
		PessoaID: p.ClienteID, Data: data, CentroCustoID: p.CentroCustoID}
	for i, pc := range p.Parcelas {
		venc, ok := br.DataISO(pc.Vencimento)
		if !ok {
			continue
		}
		val := num.DecOuZero(pc.Valor)
		po := financeiro.ParcelaOrigem{Vencimento: venc, Valor: val, FormaID: pc.FormaID, Observacao: pc.Observacao, PlanoContaID: pc.PlanoContaID,
			VoltaAoPlanoPadrao: pc.PlanoContaID == nil && i < len(anteriores) && anteriores[i].PlanoContaID != nil}
		po.DescontoPct, po.DescontoAte = financeiro.DescontoAntecipacaoDe(pc.DescontoPct, pc.DescontoAte) // OE-11
		o.Parcelas = append(o.Parcelas, po)
	}
	if deve {
		// Devolução com abatimento: as contas a receber já estão menores que as parcelas da venda.
		abatido := decimal.Zero
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(abatido), 0) FROM devolucoes WHERE pedido_id = $1`, p.ID).Scan(&abatido); err != nil {
			return "", err
		}
		if abatido.IsPositive() {
			parcelas := decimal.Zero
			for _, pc := range o.Parcelas {
				parcelas = parcelas.Add(pc.Valor)
			}
			lancado, n, err := financeiro.TotalRecebimentos(ctx, tx, "venda", p.ID)
			if err != nil {
				return "", err
			}
			switch {
			case n > 0 && lancado.Add(abatido).Equal(parcelas):
				return "", nil // nada mudou na venda: o que foi abatido continua abatido
			case n > 0:
				return "", apperr.Conflict(fmt.Sprintf("A venda nº %d tem devolução que abateu %s das contas a receber: o valor das parcelas não pode mudar. Ajuste pelo Financeiro.", p.Numero(), br.Reais(abatido)))
			}
			o.Parcelas = abaterParcelas(o.Parcelas, abatido) // venda reativada: as contas voltam já sem o que foi abatido
		}
	}
	if v, ok := ctx.Value(chaveGerente{}).(codigoConferido); ok && v.ok { // OE-06: código de gerente válido libera o limite de crédito só desta operação
		ctx = financeiro.ComLiberacaoLimite(ctx, v.gerente, func(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID, ref string) error {
			return RegistrarLiberacaoSemHistorico(ctx, tx, pedidoID, LibLimiteCredito, v.funcionario, ref)
		})
	}
	return financeiro.SincronizarOrigem(ctx, tx, o, deve)
}

// abaterParcelas tira valor das parcelas, da última para a primeira (a mesma ordem do abatimento da devolução).
func abaterParcelas(ps []financeiro.ParcelaOrigem, valor decimal.Decimal) []financeiro.ParcelaOrigem {
	out := append([]financeiro.ParcelaOrigem(nil), ps...)
	for i := len(out) - 1; i >= 0 && valor.IsPositive(); i-- {
		tira := decimal.Min(out[i].Valor, valor)
		out[i].Valor = out[i].Valor.Sub(tira)
		valor = valor.Sub(tira)
	}
	return out
}

// Uma devolucao ja distribuiu o abatimento entre parcelas reais, inclusive baixadas.
// Sem uma redistribuicao explicita, recusa mudancas financeiras para nao perder esse historico.
func conferirEdicaoFinanceiraDevolvida(ctx context.Context, tx pgx.Tx, antes Pedido, in PedidoInput) error {
	iguais := antes.DataVenda == in.Data && reflect.DeepEqual(antes.ClienteID, in.ClienteID) && reflect.DeepEqual(antes.CentroCustoID, in.CentroCustoID)
	if len(in.Parcelas) > 0 {
		iguais = iguais && len(antes.Parcelas) == len(in.Parcelas)
		f := apperr.Fields{}
		for i, p := range in.Parcelas {
			if i >= len(antes.Parcelas) {
				break
			}
			a := antes.Parcelas[i]
			iguais = iguais && a.Vencimento == p.Vencimento && reflect.DeepEqual(a.FormaID, p.FormaID) &&
				num.Dec(f, "valor", a.Valor).Equal(num.Dec(f, "valor", p.Valor)) && a.Observacao == strings.TrimSpace(p.Observacao) && a.ValeCodigo == strings.TrimSpace(p.ValeCodigo) && reflect.DeepEqual(a.PlanoContaID, p.PlanoContaID)
		}
		iguais = iguais && f.Err() == nil
	}
	if iguais {
		return nil
	}
	var abatida bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devolucoes WHERE pedido_id=$1 AND abatido>0)`, antes.ID).Scan(&abatida); err != nil {
		return err
	}
	if abatida {
		return apperr.Conflict("Esta venda tem abatimento por devolução. Não é possível alterar data, cliente, centro de custo ou parcelas (valor, vencimento e forma de pagamento). As observações da venda continuam editáveis.")
	}
	return nil
}
