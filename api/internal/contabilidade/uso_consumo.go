// Uso e consumo (YT-01, compra_itens.uso_consumo) e ativo imobilizado (CT-10, compra_itens.ativo_imobilizado) marcados na compra
// não dão crédito direto:
//   - ICMS, uso e consumo: LC 87/96, art. 33, I (crédito só a partir de 01/01/2033, redação da LC 171/2019).
//   - ICMS, ativo: LC 87/96, art. 20, § 5º (crédito à razão de 1/48 por mês, pelo CIAP). O FAQ da EFD ICMS/IPI 7.9, item 11.1.9.1,
//     manda não informar o ICMS no C100, C170 e C190; a parcela vai pelo bloco G, que o sistema não gera.
//     Na entrada, base, alíquota e valor de imposto só vão com direito a crédito (Guia Prático EFD ICMS/IPI 3.2.3, C100 e C170), o
//     CST é o x90 (C170, campo 10, exemplo 1) e o CFOP é o da destinação (campo 11).
//   - PIS/Cofins: as Leis 10.637/2002 e 10.833/2003, art. 3º, não dão crédito sobre o material de uso e consumo do comércio (CST
//     70). O do ativo (inciso VI, só para locação, produção ou serviços) é escriturado em F120 ou F130, nunca no C170: se o item vai
//     no C170, o CST é 98 (Guia Prático EFD-Contribuições 1.35, C100 e C170).
// A compra sem marca continua com o crédito da nota: o sistema não tem como saber o destino dela.

package contabilidade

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

// destino é o que a marca da compra diz de um item da NF-e; destinoRevenda (sem marca) credita como a nota diz.
type destino uint8

const (
	destinoRevenda destino = iota
	destinoUso             // uso e consumo
	destinoAtivo           // ativo imobilizado
)

// marcasDaNota é o que as compras de uma chave de acesso dizem sobre a NF-e: itens são os nItem marcados; semUso e semAtivo contam
// as linhas marcadas sem o número do item (ele só é gravado quando a compra leva o XML lido); inteira vale quando falta essa
// ligação e todas as linhas das compras da chave são marcadas, e então nenhum item da nota credita.
type marcasDaNota struct {
	itens            map[int]destino
	semUso, semAtivo int
	inteira          destino
	// ativoComoUso: linhas do ativo sem ligação numa nota inteira que também tem uso e consumo; não dá para saber quais itens são.
	ativoComoUso int
}

func (m marcasDaNota) de(nItem int) destino {
	if d := m.itens[nItem]; d != destinoRevenda {
		return d
	}
	return m.inteira
}

// linhasMarcadas lê as marcas pela chave de acesso, sem olhar a loja: a compra pode ter sido lançada em outra loja que não a da
// nota (o RLS já separa as empresas). Compra mista sem a ligação fica em semUso e semAtivo, e quem chama avisa em vez de adivinhar.
func linhasMarcadas(ctx context.Context, tx pgx.Tx, chaves []string) (map[string]marcasDaNota, error) {
	out := map[string]marcasDaNota{}
	if len(chaves) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT c.nfe_chave, ci.n_item_xml, ci.uso_consumo, ci.ativo_imobilizado FROM compras c JOIN compra_itens ci ON ci.compra_id = c.id
		WHERE c.deleted_at IS NULL AND c.nfe_chave <> '' AND c.nfe_chave = ANY($1)`, chaves)
	if err != nil {
		return nil, err
	}
	revenda, comUso := map[string]bool{}, map[string]bool{}
	var chave string
	var n *int
	var uso, ativo bool
	if _, err := pgx.ForEachRow(rows, []any{&chave, &n, &uso, &ativo}, func() error {
		if !uso && !ativo {
			revenda[chave] = true
			return nil
		}
		d := destinoAtivo
		if uso {
			d, comUso[chave] = destinoUso, true
		}
		m := out[chave]
		switch {
		case n != nil:
			if m.itens == nil {
				m.itens = map[int]destino{}
			}
			m.itens[*n] = d
		case uso:
			m.semUso++
		default:
			m.semAtivo++
		}
		out[chave] = m
		return nil
	}); err != nil {
		return nil, err
	}
	for chave, m := range out {
		if m.semUso+m.semAtivo == 0 || revenda[chave] {
			continue
		}
		m.inteira = destinoAtivo
		if comUso[chave] {
			m.inteira, m.ativoComoUso = destinoUso, m.semAtivo
		}
		m.semUso, m.semAtivo = 0, 0
		out[chave] = m
	}
	return out, nil
}

// avisosSemLigacao são os avisos das marcas que não dá para achar na NF-e. imposto é o que o arquivo apura.
type avisosSemLigacao struct {
	imposto                     string
	uso, ativo                  int // linhas cujo crédito continuou
	notasInteiras, ativoComoUso int
	notasDeAtivoInteiras        int
}

func (a *avisosSemLigacao) somar(m marcasDaNota) {
	a.uso, a.ativo, a.ativoComoUso = a.uso+m.semUso, a.ativo+m.semAtivo, a.ativoComoUso+m.ativoComoUso
	switch m.inteira {
	case destinoUso:
		a.notasInteiras++
	case destinoAtivo:
		a.notasDeAtivoInteiras++
	}
}

// notaInteira completa o aviso do uso e consumo quando alguma nota saiu sem crédito por inteiro.
func (a avisosSemLigacao) notaInteira() string {
	if a.notasInteiras == 0 {
		return ""
	}
	out := fmt.Sprintf(" Sem o XML anexado à compra, mas com todas as linhas marcadas, a nota inteira ficou sem crédito (%s).", texto.Plural(a.notasInteiras, "nota", "notas"))
	if a.ativoComoUso > 0 {
		out += fmt.Sprintf(" %s do ativo imobilizado sem vínculo com o item %s como uso e consumo: confira o CFOP e o CIAP.", texto.Plural(a.ativoComoUso, "linha", "linhas"), texto.Forma(a.ativoComoUso, "entrou", "entraram"))
	}
	return out
}

func (a avisosSemLigacao) pendencias() []sped.PendenciaSPED {
	var out []sped.PendenciaSPED
	aviso := func(codigo, f string, v ...any) {
		out = append(out, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: codigo, Texto: fmt.Sprintf(f, v...)})
	}
	const continuou = "%s %s em compra sem o XML anexado: não é possível identificar o item da NF-e, e o crédito de %s da nota foi mantido. Importe o XML na compra ou estorne no PVA."
	if a.uso > 0 {
		aviso("uso_consumo_sem_item", continuou, texto.Plural(a.uso, "linha", "linhas"), "de uso e consumo", a.imposto)
	}
	if a.ativo > 0 {
		aviso("ativo_sem_item", continuou, texto.Plural(a.ativo, "linha", "linhas"), "do ativo imobilizado", a.imposto)
	}
	if a.notasDeAtivoInteiras > 0 {
		aviso("ativo_nota_inteira", "Sem o XML anexado à compra, mas com todas as linhas do ativo imobilizado, a nota inteira ficou sem crédito direto (%s).", texto.Plural(a.notasDeAtivoInteiras, "nota", "notas"))
	}
	return out
}

// cfopDaDestinacao troca o CFOP de entrada derivado do fornecedor pelo da destinação. Uso e consumo: 1556 (compra), 1407 (com ST),
// 1557 (transferência) e 1653 (combustível por consumidor). Ativo: 1551, 1406 (com ST) e 1552. Energia, comunicação, transporte,
// remessas e bonificações (2xx, 3xx, 6xx e 9xx) já dizem a destinação e ficam como estão. A importação (3) não tem CFOP de ST.
func cfopDaDestinacao(cfop string, st bool, d destino) string {
	if len(cfop) != 4 || d == destinoRevenda {
		return cfop
	}
	compra, transferencia, comST := "556", "557", "407"
	if d == destinoAtivo {
		compra, transferencia, comST = "551", "552", "406"
	}
	switch suf := cfop[1:]; {
	case strings.HasPrefix(suf, "65"): // antes do grupo 6xx: o combustível tem CFOP de consumo próprio
		if d == destinoUso {
			return cfop[:1] + "653"
		}
		return cfop[:1] + compra
	case strings.ContainsRune("2369", rune(suf[0])):
		return cfop
	case strings.HasPrefix(suf, "15") || suf == "408" || suf == "409" || suf == "552" || suf == "557":
		return cfop[:1] + transferencia
	case st && cfop[0] != '3':
		return cfop[:1] + comST
	}
	return cfop[:1] + compra
}

// marcarDestino tira o crédito direto de ICMS da linha marcada. situacao é o CST ou o CSOSN do fornecedor.
func marcarDestino(it *sped.ItemDoc, d destino, origem int, situacao string) {
	if d == destinoRevenda {
		return
	}
	st := slices.Contains([]string{"10", "30", "60", "70", "201", "202", "203", "500"}, situacao) || it.VlST.IsPositive() || it.VlFCPST.IsPositive() ||
		len(it.CFOP) == 4 && it.CFOP[1:3] == "40"
	it.UsoConsumo, it.Ativo = d == destinoUso, d == destinoAtivo
	it.CFOP = cfopDaDestinacao(it.CFOP, st, d)
	it.CST = fmt.Sprintf("%d90", origem)
	it.BCSemCredito, it.ICMSSemCredito = it.BC, it.Vl
	it.BC, it.Aliq, it.Vl, it.RedBC = decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
}

// tipoDoItem é o TIPO_ITEM do 0200 que a marca dá: 07 uso e consumo, 08 ativo imobilizado; vazio = mercadoria.
func tipoDoItem(it sped.ItemDoc) string {
	switch {
	case it.UsoConsumo:
		return "07"
	case it.Ativo:
		return "08"
	}
	return ""
}

// semCreditoNoCabecalho tira do VL_BC_ICMS e do VL_ICMS do C100 o que as linhas sem crédito levavam.
func semCreditoNoCabecalho(bc, icms *decimal.Decimal, itens []sped.ItemDoc) {
	for _, it := range itens {
		*bc = decimal.Max(bc.Sub(it.BCSemCredito), decimal.Zero)
		*icms = decimal.Max(icms.Sub(it.ICMSSemCredito), decimal.Zero)
	}
}
