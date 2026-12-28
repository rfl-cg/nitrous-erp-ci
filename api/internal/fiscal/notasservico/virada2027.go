package notasservico

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// Virada de 2027 (V27-04): o PIS e a Cofins deixam de existir em 1º/01/2027 (EC 132/2023, ADCT art. 126, II; LC 214/2025, arts. 542 e
// 544, III) e a retenção na fonte sobre serviços passa a alcançar só a CSLL (art. 509) e o IR com a CSLL (art. 502). A nota de serviço
// com competência de 2027 em diante não calcula nem desconta as duas retenções; a de competência até 31/12/2026 fica como antes.
const (
	informativoPISCOFINSServico = "O PIS e a Cofins deixaram de existir em 2027 (LC 214/2025): os valores dessas retenções informados na nota ou no cadastro do serviço não foram aplicados. CSLL, IR e INSS permanecem."
	avisoPISCOFINSNoXML         = "O XML traz PIS ou Cofins em nota de 2027, quando as duas contribuições já não existem: confira com quem emitiu."
	avisoPISCOFINSRetidos       = "A nota indica PIS ou Cofins retidos, mas as duas contribuições deixaram de existir em 2027: o valor a pagar não os desconta. Confira com o prestador antes de confirmar."
	notaPISCOFINSExtinto        = "Extinto em 2027: não é retenção"
	avisoVendaAntesDaVirada     = "A venda desta nota é de 2026 e a competência é de 2027 em diante, então ela sai sem PIS e Cofins. Se o serviço foi prestado em 2026, ajuste a competência."
	retencaoSegueOPagamento     = "PIS e Cofins retidos numa nota de 2026: a retenção vale pela data do pagamento e foi extinta em 1º/01/2027 (LC 214/2025); das contribuições, apenas a CSLL permanece. Se o pagamento for feito agora, combine o valor antes de "
	avisoRetencaoPagamento2027  = retencaoSegueOPagamento + "pagar ou receber. Os valores da nota não foram alterados."
	avisoRetencaoRecebida2027   = retencaoSegueOPagamento + "pagar. Os valores da nota não foram alterados."
)

// retencaoPagaDepoisDaVirada: a retenção na fonte de PIS e Cofins segue a data do pagamento (Lei 10.833/2003, art. 30; LC 214/2025,
// arts. 502 e 509), mas o corte das contas segue a competência. A nota de 2026 com as duas retidas, vista de 2027 em diante, leva o
// aviso; nenhum valor muda.
func retencaoPagaDepoisDaVirada(competencia string, retida bool, hoje time.Time) bool {
	t, ok := br.DataISO(competencia)
	return ok && retida && !fiscal.PISCOFINSExtinto(t) && fiscal.PISCOFINSExtinto(hoje.In(br.Fuso))
}

// avisarRetencaoPagamento acrescenta o aviso à nota emitida pela loja: PIS e Cofins só saem do líquido com «Descontar impostos».
func avisarRetencaoPagamento(n *NotaServico, hoje time.Time) {
	retida := n.DescontarImpostos && (num.DecOuZero(n.Totais.PIS).IsPositive() || num.DecOuZero(n.Totais.COFINS).IsPositive())
	if n.Status != Cancelada && retencaoPagaDepoisDaVirada(n.Competencia, retida, hoje) {
		n.Informativos = append(n.Informativos, avisoRetencaoPagamento2027)
	}
}

// tirarPISCOFINSServico apaga o PIS e a Cofins digitados (ou vindos do cadastro do serviço) quando a competência é de 2027 em diante.
// Diz se havia algum valor a apagar.
func tirarPISCOFINSServico(e *entradaCalculo, competencia time.Time) bool {
	if !fiscal.PISCOFINSExtinto(competencia) {
		return false
	}
	havia := false
	for _, v := range []*valorImposto{&e.impostos.pis, &e.impostos.cofins} {
		havia = havia || !v.aliquota.IsZero() || !v.valor.IsZero()
		*v = valorImposto{}
	}
	return havia
}

// avisarVendaAntesDaVirada: a nota gerada em janeiro de uma venda de dezembro nasce com a competência de janeiro; quem confere decide.
func avisarVendaAntesDaVirada(ctx context.Context, tx pgx.Tx, n *NotaServico) error {
	if !n.Editavel || n.PedidoID == nil || !competenciaSemPISCOFINS(n.Competencia) {
		return nil
	}
	var venda *time.Time
	if err := tx.QueryRow(ctx, `SELECT data_venda FROM pedidos WHERE id = $1`, *n.PedidoID).Scan(&venda); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if venda != nil && !fiscal.PISCOFINSExtinto(*venda) {
		n.Informativos = append(n.Informativos, avisoVendaAntesDaVirada)
	}
	return nil
}

// juntarInformativos soma aos avisos da nota lida os do cálculo, que não ficam gravados.
func juntarInformativos(lidos, doCalculo []string) []string {
	for _, a := range doCalculo {
		if !slices.Contains(lidos, a) {
			lidos = append(lidos, a)
		}
	}
	return lidos
}

// competenciaSemPISCOFINS é o mesmo corte para a competência AAAA-MM-DD de uma nota recebida ou importada; vazia ou inválida = não.
func competenciaSemPISCOFINS(competencia string) bool {
	t, ok := br.DataISO(competencia)
	return ok && fiscal.PISCOFINSExtinto(t)
}
