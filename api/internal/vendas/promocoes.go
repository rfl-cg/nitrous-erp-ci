package vendas

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// OE-22: a promoção e o cupom no pedido. O motor é do pacote itens (itens.AplicarPromocoesTx, o mesmo da simulação e do MCP); aqui
// só se liga o resultado às linhas: o desconto fica em desconto_promocao e desconto_cupom (separado do manual), entra no subtotal
// da linha e nos totais, e a comissão, a margem, as devoluções e a nota fiscal já leem o subtotal.

type promoPedido struct {
	cupomID *uuid.UUID
	versao  int
	cupom   decimal.Decimal
	desc    decimal.Decimal // promoção + cupom de todas as linhas
}

// aplicarPromocoes calcula (ou conserva) a promoção e o cupom das linhas. Sem promoção ativa e sem cupom, nenhum desconto é aplicado
// (o pedido segue o caminho de sempre), mas a versão do cálculo é carimbada. Pedido já gravado cujas linhas, data e cupom não mudaram conserva o que foi gravado, mesmo que
// a promoção tenha acabado (o pedido gravado não muda sozinho). Qualquer mudança nas linhas calcula tudo de novo, na data do documento.
func aplicarPromocoes(ctx context.Context, tx pgx.Tx, f apperr.Fields, loja uuid.UUID, data string, in PedidoInput, antes *Pedido, linhas []linha, tot *totaisLinhas, recalcular bool) (promoPedido, error) {
	var out promoPedido
	codigo := ""
	switch {
	case in.CupomCodigo != nil:
		codigo = strings.TrimSpace(*in.CupomCodigo)
	case antes != nil:
		codigo = antes.CupomCodigo
	}
	// pedido de antes das promoções (promo_versao 0): editar linha, quantidade ou data não aplica as promoções de hoje às linhas que
	// ninguém mexeu (o pedido gravado não muda sozinho). Só cupom informado ou «recalcular preços» pedem o cálculo.
	if antes != nil && antes.PromoVersao == 0 && !recalcular && (in.CupomCodigo == nil || strings.TrimSpace(*in.CupomCodigo) == "") {
		return out, nil
	}
	baixar := func(l *linha, promo, cupom decimal.Decimal) {
		l.descPromo, l.descCupom = promo, cupom
		l.sub = decimal.Max(l.sub.Sub(promo).Sub(cupom), decimal.Zero)
		tira := promo.Add(cupom)
		out.desc = out.desc.Add(tira)
		if l.tipo == "produto" {
			tot.produtos = tot.produtos.Sub(tira)
		} else {
			tot.servicos = tot.servicos.Sub(tira)
		}
	}
	if antes != nil && !recalcular && mesmasLinhasDePreco(*antes, linhas, loja, data, codigo) {
		out.versao = antes.PromoVersao
		out.cupomID = antes.CupomID
		for i := range linhas {
			a := antes.Itens[i]
			dp := num.DecOuZero(a.DescontoPromocao)
			dc := num.DecOuZero(a.DescontoCupom)
			linhas[i].promoID, linhas[i].promoOrigem = a.PromocaoID, a.PromocaoOrigem
			baixar(&linhas[i], dp, dc)
			out.cupom = out.cupom.Add(dc)
		}
		return out, nil
	}
	tem, err := itens.TemPromocoes(ctx, tx)
	if err != nil {
		return out, err
	}
	if !tem && codigo == "" {
		// sem promoção nem cupom, o pedido salvo hoje também leva a versão do cálculo: se uma promoção surgir depois e as linhas
		// mudarem, ela entra. Só o pedido de antes da feature (versão 0, tratado acima) fica sem ela.
		out.versao = itens.VersaoCalculoPromo
		return out, nil
	}
	lp := make([]itens.LinhaPromo, len(linhas))
	for i, l := range linhas {
		manual := strings.EqualFold(strings.TrimSpace(in.Itens[i].PrecoOrigem), origemManual) || l.origem == origemManual
		lp[i] = itens.LinhaPromo{ItemID: l.itemID, Qtd: l.qtd, Cheio: l.cheio, Manual: l.descValor.Round(2), Travada: manual}
	}
	pid := uuid.Nil
	if antes != nil {
		pid = antes.ID
	}
	r, err := itens.AplicarPromocoesTx(ctx, tx, itens.AplicarPromocoesIn{LojaID: loja, Data: data, Linhas: lp, CupomCodigo: codigo, PedidoID: pid})
	if err != nil {
		return out, err
	}
	if codigo != "" && r.CupomErro != "" {
		f.Add("cupom_codigo", r.CupomErro)
	}
	for i := range linhas {
		d := r.Linhas[i]
		linhas[i].promoID, linhas[i].promoOrigem = d.PromocaoID, d.Origem
		baixar(&linhas[i], d.Promocao, d.Cupom)
	}
	out.versao = itens.VersaoCalculoPromo
	if r.Cupom != nil {
		id := r.Cupom.ID
		out.cupomID, out.cupom = &id, r.Cupom.Desconto
	}
	return out, nil
}

// mesmasLinhasDePreco: o pedido gravado tem as mesmas linhas (produto, quantidade, valor e desconto manual), a mesma data e o mesmo cupom.
func mesmasLinhasDePreco(antes Pedido, linhas []linha, loja uuid.UUID, data, codigo string) bool {
	if antes.LojaID != loja || len(antes.Itens) != len(linhas) || !strings.EqualFold(antes.CupomCodigo, codigo) {
		return false
	}
	dataAntes := antes.DataOrcamento
	if antes.Etapa == Venda {
		dataAntes = antes.DataVenda
	}
	if dataAntes != "" && data != "" && dataAntes != data {
		return false
	}
	for i, l := range linhas {
		a := antes.Itens[i]
		q := num.DecOuZero(a.Quantidade)
		v := num.DecOuZero(a.ValorUnit)
		d := num.DecOuZero(a.Desconto)
		if a.ItemID != l.itemID || !q.Equal(l.qtd) || !v.Equal(l.valor) || !d.Equal(l.desc) || a.DescontoTipo != l.descTipo {
			return false
		}
	}
	return true
}

// gravarPromocoes grava o cupom e o uso dele no pedido. O uso só é gasto na venda (orçamento só confere que o cupom vale);
// gravar de novo o mesmo pedido não gasta outro uso.
func gravarPromocoes(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, etapa string, p promoPedido) error {
	if _, err := tx.Exec(ctx, `UPDATE pedidos SET cupom_id = $2, promo_versao = $3 WHERE id = $1`, pedido, p.cupomID, p.versao); err != nil {
		return err
	}
	if p.cupomID != nil && etapa == Venda {
		if _, err := tx.Exec(ctx, `DELETE FROM cupom_usos WHERE pedido_id = $1 AND cupom_id <> $2`, pedido, *p.cupomID); err != nil {
			return err
		}
		return itens.ConsumirCupom(ctx, tx, *p.cupomID, pedido, p.cupom)
	}
	return itens.LiberarCupons(ctx, tx, pedido)
}

// ajustarParcelasDeClienteAntigo: um cliente que não conhece a promoção calcula o total sem ela e manda parcelas que somam esse valor
// (total do servidor + desconto promocional). Em vez de recusar, as parcelas são reduzidas em proporção, pela regra «por acumulado»
// (num.RatearAcumulado: o centavo cai onde o acumulado arredondado pede, não necessariamente na última; veja o cabeçalho de
// platform/num/rateio.go) e a resposta traz `aviso_promocao`.
// Parcelas que já somam o total do servidor, ou qualquer outra soma, ficam como vieram (e seguem a conferência de sempre).
func ajustarParcelasDeClienteAntigo(parcelas []ParcelaPedidoInput, total, desconto decimal.Decimal) bool {
	if len(parcelas) == 0 || !desconto.IsPositive() || !total.IsPositive() {
		return false
	}
	f := apperr.Fields{}
	vals := make([]decimal.Decimal, len(parcelas))
	soma := decimal.Zero
	for i, p := range parcelas {
		vals[i] = num.Moeda(f, "v", p.Valor)
		soma = soma.Add(vals[i])
	}
	if f.Err() != nil || !soma.Equal(total.Add(desconto)) {
		return false
	}
	for i, v := range num.RatearAcumulado(total, vals, nil) {
		parcelas[i].Valor = num.S2(v)
	}
	return true
}
