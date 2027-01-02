package notas

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// tirarPISCOFINSDaNota zera o PIS e a Cofins (extintos em 2027) dos itens e dos totais da nota em memória.
func tirarPISCOFINSDaNota(n *NotaFiscal) {
	for i := range n.Itens {
		n.Itens[i].Impostos.PIS, n.Itens[i].Impostos.COFINS = pcVazio(""), pcVazio("")
	}
	n.Totais.PIS, n.Totais.COFINS = zero2(), zero2()
}

// dataDeAnoPassado diz se a data de emissão que voltou da tela é a mesma já gravada no rascunho e é de um ano anterior ao de agora, no fuso
// da loja (o do dhEmi: às 23h de 31/12 no Amazonas já é 2027 em Brasília, mas o rascunho é de 2026). A nota
// sai com a data do envio e PIS, Cofins, IBS e CBS mudam de um ano para o outro: a data que ficou parada passa a ser a de agora, e o
// cálculo vale para o dia em que a nota vai sair (rascunho de 31/12/2026 salvo em 2027). Data trocada pela pessoa, ou de um ano adiante
// (só existe digitada), fica como veio.
func dataDeAnoPassado(gravada time.Time, digitada string, agora time.Time, fuso *time.Location) bool {
	f := apperr.Fields{}
	d := num.DataHora(f, "emissao", digitada, agora)
	return f.Err() == nil && d.Truncate(time.Minute).Equal(gravada.Truncate(time.Minute)) && gravada.In(fuso).Year() < agora.In(fuso).Year()
}

// mudouDeAnoComIBSCBS diz se o documento leva o grupo de valores do IBS/CBS calculado num ano e passaria a ter data de outro.
func mudouDeAnoComIBSCBS(nf fiscal.Nota, nova time.Time) bool {
	if nova.Year() == nf.Emissao.In(fusoUF(nf.UF)).Year() {
		return false
	}
	return slices.ContainsFunc(nf.Itens, func(it fiscal.Item) bool { return it.IBSCBS != nil && it.IBSCBS.Grupo != nil })
}

// gravarSemPISCOFINS faz o mesmo na nota gravada: itens e totais passam a dizer o que o XML enviado diz.
func gravarSemPISCOFINS(ctx context.Context, tx pgx.Tx, n *NotaFiscal) error {
	tirarPISCOFINSDaNota(n)
	vazio, err := json.Marshal(pcVazio(""))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE nota_itens SET tributos = jsonb_set(jsonb_set(tributos, '{pis}', $2::jsonb), '{cofins}', $2::jsonb) WHERE nota_id = $1`, n.ID, vazio); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE notas_fiscais SET total_pis = 0, total_cofins = 0 WHERE id = $1`, n.ID)
	return err
}
