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

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/platform/texto"
)

// usoDaNota é o que as compras de uma chave de acesso dizem sobre o uso e consumo da NF-e: itens são os nItem marcados; semItem
// conta as linhas marcadas sem o número do item (ele só é gravado quando a compra leva o XML lido); inteira vale quando falta essa
// ligação e todas as linhas das compras da chave são de uso e consumo, e então não é preciso saber qual item é qual.
type usoDaNota struct {
	itens   map[int]bool
	semItem int
	inteira bool
}

func (u usoDaNota) marca(nItem int) bool { return u.inteira || u.itens[nItem] }

// linhasUsoConsumo lê as marcas pela chave de acesso, sem olhar a loja: a compra pode ter sido lançada em outra loja que não a
// da nota (o RLS já separa as empresas). Compra mista sem a ligação fica em semItem, e quem chama avisa em vez de adivinhar.
func linhasUsoConsumo(ctx context.Context, tx pgx.Tx, chaves []string) (map[string]usoDaNota, error) {
	out := map[string]usoDaNota{}
	if len(chaves) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT c.nfe_chave, ci.n_item_xml, ci.uso_consumo FROM compras c JOIN compra_itens ci ON ci.compra_id = c.id
		WHERE c.deleted_at IS NULL AND c.nfe_chave <> '' AND c.nfe_chave = ANY($1)`, chaves)
	if err != nil {
		return nil, err
	}
	mista := map[string]bool{}
	var chave string
	var n *int
	var uso bool
	if _, err := pgx.ForEachRow(rows, []any{&chave, &n, &uso}, func() error {
		if !uso {
			mista[chave] = true
			return nil
		}
		u := out[chave]
		if n == nil {
			u.semItem++
		} else {
			if u.itens == nil {
				u.itens = map[int]bool{}
			}
			u.itens[*n] = true
		}
		out[chave] = u
		return nil
	}); err != nil {
		return nil, err
	}
	for chave, u := range out {
		if u.semItem > 0 && !mista[chave] {
			u.inteira, u.semItem = true, 0
			out[chave] = u
		}
	}
	return out, nil
}

// avisoNotaInteira completa o aviso do uso e consumo quando alguma nota saiu sem crédito por inteiro.
func avisoNotaInteira(notas int) string {
	if notas == 0 {
		return ""
	}
	return fmt.Sprintf(" Sem o XML anexado à compra, mas com todas as linhas de uso e consumo, saiu sem crédito a nota inteira (%s).", texto.Plural(notas, "nota", "notas"))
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
