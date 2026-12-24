package contabilidade

// Uso e consumo marcado na compra (YT-01, compra_itens.uso_consumo) não dá crédito:
//   - ICMS: LC 87/96, art. 33, I (crédito do material de uso e consumo só a partir de 01/01/2033, redação da LC 171/2019). Na entrada,
//     base, alíquota e valor de imposto só vão com direito a crédito (Guia Prático EFD ICMS/IPI 3.2.3, C100 e C170), o CST é o x90
//     (C170, campo 10, exemplo 1) e o CFOP é o da destinação (campo 11).
//   - PIS/Cofins: as Leis 10.637/2002 e 10.833/2003, art. 3º, dão crédito sobre mercadoria para revenda e insumo de serviço ou
//     produção; o material de uso e consumo do comércio não é nenhum dos dois (CST 70).
// A compra sem a marca continua com o crédito da nota: o sistema não tem como saber o destino dela.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/platform/texto"
)

type notaDaLoja struct {
	loja  uuid.UUID
	chave string
}

// linhasUsoConsumo são os itens (nItem) das NF-e marcados como uso e consumo na compra lançada a partir delas. O número do item só
// é gravado quando a compra leva o XML lido; semItem conta, por nota, as linhas marcadas que não o têm (não dá para saber qual
// item da nota é, e quem chama avisa).
func linhasUsoConsumo(ctx context.Context, tx pgx.Tx, chaves []string) (itens map[notaDaLoja]map[int]bool, semItem map[notaDaLoja]int, err error) {
	itens, semItem = map[notaDaLoja]map[int]bool{}, map[notaDaLoja]int{}
	if len(chaves) == 0 {
		return itens, semItem, nil
	}
	rows, err := tx.Query(ctx, `SELECT c.loja_id, c.nfe_chave, ci.n_item_xml FROM compras c JOIN compra_itens ci ON ci.compra_id = c.id
		WHERE c.deleted_at IS NULL AND c.nfe_chave = ANY($1) AND ci.uso_consumo`, chaves)
	if err != nil {
		return nil, nil, err
	}
	var k notaDaLoja
	var n *int
	_, err = pgx.ForEachRow(rows, []any{&k.loja, &k.chave, &n}, func() error {
		if n == nil {
			semItem[k]++
			return nil
		}
		if itens[k] == nil {
			itens[k] = map[int]bool{}
		}
		itens[k][*n] = true
		return nil
	})
	return itens, semItem, err
}

// avisoUsoSemItem é o aviso das linhas marcadas que não dá para achar na NF-e: o crédito da nota continuou.
func avisoUsoSemItem(linhas int, imposto string) sped.PendenciaSPED {
	return sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "uso_consumo_sem_item",
		Texto: fmt.Sprintf("%s de uso e consumo em compra sem o XML anexado: não dá para saber qual item da NF-e é, e o crédito de %s da nota continuou. Importe o XML na compra ou estorne no PVA.",
			texto.Plural(linhas, "linha", "linhas"), imposto)}
}

// cfopUsoConsumo troca o CFOP de entrada derivado do fornecedor pelo da destinação: 1556 (compra), 1407 (compra com ST), 1557
// (transferência) e 1653 (combustível por consumidor). Energia, comunicação, transporte, remessas e bonificações (2xx, 3xx, 6xx e
// 9xx) já dizem a destinação e ficam como estão. A importação (3) não tem CFOP próprio de ST.
func cfopUsoConsumo(cfop string, st bool) string {
	if len(cfop) != 4 {
		return cfop
	}
	switch suf := cfop[1:]; {
	case strings.HasPrefix(suf, "65"): // antes do grupo 6xx: o combustível tem CFOP de consumo próprio
		return cfop[:1] + "653"
	case strings.ContainsRune("2369", rune(suf[0])):
		return cfop
	case strings.HasPrefix(suf, "15") || suf == "408" || suf == "409":
		return cfop[:1] + "557"
	case st && cfop[0] != '3':
		return cfop[:1] + "407"
	}
	return cfop[:1] + "556"
}

// marcarUsoConsumo tira o crédito de ICMS da linha. situacao é o CST ou o CSOSN do fornecedor.
func marcarUsoConsumo(it *sped.ItemDoc, origem int, situacao string) {
	st := slices.Contains([]string{"10", "30", "60", "70", "201", "202", "203", "500"}, situacao) || it.VlST.IsPositive() || it.VlFCPST.IsPositive() ||
		len(it.CFOP) == 4 && it.CFOP[1:3] == "40"
	it.UsoConsumo = true
	it.CFOP = cfopUsoConsumo(it.CFOP, st)
	it.CST = fmt.Sprintf("%d90", origem)
	it.BCSemCredito, it.ICMSSemCredito = it.BC, it.Vl
	it.BC, it.Aliq, it.Vl, it.RedBC = decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
}

// semCreditoNoCabecalho tira do VL_BC_ICMS e do VL_ICMS do C100 o que as linhas sem crédito levavam.
func semCreditoNoCabecalho(bc, icms *decimal.Decimal, itens []sped.ItemDoc) {
	for _, it := range itens {
		*bc = decimal.Max(bc.Sub(it.BCSemCredito), decimal.Zero)
		*icms = decimal.Max(icms.Sub(it.ICMSSemCredito), decimal.Zero)
	}
}
