package vendas

import (
	"context"
	"fmt"
	"nitrous/api/internal/estoque/movimento"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	cadItens "nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// totaisLinhas são as somas das linhas de um documento (pedido), antes do desconto geral e do frete.
type totaisLinhas struct {
	produtos, servicos, bruto, descontos decimal.Decimal
}

// calcularLinhas valida os itens de um documento e calcula preço, desconto e subtotal de cada linha.
// jaTinha diz se o item já estava no documento (um item inativo só passa nesse caso).
func calcularLinhas(ctx context.Context, tx pgx.Tx, loja uuid.UUID, f apperr.Fields, itens []PedidoItemInput, jaTinha func(uuid.UUID) bool, rg *regrasDoPedido) ([]linha, totaisLinhas, error) {
	t := totaisLinhas{}
	ids := make([]uuid.UUID, 0, len(itens))
	tabelas := []uuid.UUID{}
	for _, it := range itens {
		ids = append(ids, it.ItemID)
		if it.TabelaID != nil {
			tabelas = append(tabelas, *it.TabelaID)
		}
	}
	if err := confere(ctx, tx, f, "itens", "itens", ids...); err != nil {
		return nil, t, err
	}
	if err := confere(ctx, tx, f, "itens", "tabelas", tabelas...); err != nil {
		return nil, t, err
	}
	if err := f.Err(); err != nil {
		return nil, t, err
	}
	info, err := carregarItens(ctx, tx, loja, ids)
	if err != nil {
		return nil, t, err
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return nil, t, err
	}
	var gravadas []PedidoItem
	if rg != nil {
		gravadas = rg.caixas
	}
	caixas, incertas, err := caixasDasLinhas(itens, gravadas)
	if err != nil {
		return nil, t, err
	}
	linhas := make([]linha, len(itens))
	cem := decimal.NewFromInt(100)
	for i, it := range itens {
		campo := fmt.Sprintf("itens.%d.", i)
		inf := info[it.ItemID]
		if !inf.ativo && !jaTinha(it.ItemID) {
			f.Add(campo+"item_id", inf.nome+" está inativo.")
		}
		l := linha{itemID: it.ItemID, tipo: inf.tipo, detalhes: strings.TrimSpace(it.Detalhes), unidade: inf.unidade, custo: inf.custo, composicao: inf.composicao, garantiaMeses: inf.garantiaMeses,
			qtd: precisao.QuantidadePositiva(f, campo+"quantidade", it.Quantidade), desc: num.Dec(f, campo+"desconto", it.Desconto), descTipo: it.DescontoTipo,
			opcional: it.Opcional, aceito: it.OpcionalAceito}
		if l.descTipo == "" {
			l.descTipo = "valor"
		}
		// fator-61b: a linha cuja embalagem saiu do cadastro segue na caixa gravada, sem id
		gravada := caixas[i]
		emCaixa := it.EmbalagemID != nil || gravada != nil
		var preco decimal.Decimal
		var tab *uuid.UUID
		var achou bool
		if emCaixa {
			preco, tab, achou, err = cadItens.PrecoDaCaixaTx(ctx, tx, loja, it.ItemID, it.TabelaID)
		} else {
			preco, tab, achou, err = cadItens.PrecoNaTabela(ctx, tx, it.ItemID, it.TabelaID)
		}
		if err != nil {
			return nil, t, err
		}
		l.tabela = tab
		digitado := strings.TrimSpace(it.ValorUnit) != ""
		var valorDigitado decimal.Decimal
		if digitado {
			valorDigitado = precisao.Unitario(f, campo+"valor_unit", it.ValorUnit)
		}
		// OE-24: regras da tabela (vigência, quantidade mínima). Veja precoDaLinha para a regra completa.
		base := inf.preco
		if achou {
			base = preco
		}
		if emCaixa || !l.qtd.IsPositive() {
			// linha de embalagem não usa regras; quantidade inválida já é erro acima, no literal da linha
			switch {
			case digitado:
				l.valor = valorDigitado
			default:
				l.valor = base
			}
		} else {
			r, err := precoDaLinha(ctx, tx, loja, rg, i, it, l.qtd, digitado, valorDigitado, base, jaTinha(it.ItemID))
			if err != nil {
				return nil, t, err
			}
			l.valor, l.origem = r.valor, r.origem
			if r.tabela != nil {
				l.tabela = r.tabela
			}
		}
		if digitado && !emCaixa {
			l.mudouPreco = !l.valor.Equal(base) // REG-01: o valor digitado difere do preço de lista
		}
		l.lista = base
		if l.origem != "" && l.origem != origemManual {
			l.lista = l.valor // preço da regra da tabela (quantidade, vigência) é a lista
		}
		if l.valor.IsNegative() || l.desc.IsNegative() {
			f.Add(campo+"valor_unit", "Valores não podem ser negativos.")
		}
		cheio := l.qtd.Mul(l.valor)
		if emCaixa && l.tipo == "produto" {
			// OE-10: a linha é digitada na embalagem (2 fardos × R$ 20,50); o estoque e a nota seguem na unidade base
			var e cadItens.EmbalagemLinha
			var msg string
			if it.EmbalagemID != nil {
				if e, msg, err = cadItens.EmbalagemDaLinha(ctx, tx, it.ItemID, *it.EmbalagemID, "venda"); err != nil {
					return nil, t, err
				}
			} else {
				e = cadItens.EmbalagemLinha{Sigla: gravada.EmbalagemSigla, Fator: num.DecOuZero(gravada.EmbalagemFator)}
			}
			if msg == "" && gravada != nil {
				if incertas[i] && !e.Fator.Equal(num.DecOuZero(gravada.EmbalagemFator)) {
					return nil, t, apperr.InvalidMsg(cadItens.MsgCaixaAmbigua)
				}
				e = e.NaCaixaGravada(num.DecOuZero(gravada.EmbalagemFator), base)
				e.Sigla = gravada.EmbalagemSigla // renomear a caixa no cadastro não muda o nome na linha salva
			} else if msg == "" && it.Fator != "" && !num.TextoOuZero(it.Fator).Equal(e.Fator) {
				f.Add(campo+"fator", "O fator desta embalagem foi alterado no cadastro. Escolha a unidade da linha novamente.")
			}
			if msg != "" {
				f.Add(campo+"embalagem_id", msg)
			} else {
				precoEmb := l.valor // o preço digitado já é o da embalagem
				if digitado {
					l.mudouPreco = !precoEmb.Equal(e.PrecoDe(base))
				} else {
					precoEmb = e.PrecoDe(l.valor) // sem preço digitado, l.valor é o da unidade na tabela
				}
				l.lista = e.UnitarioBase(e.PrecoDe(base), precisao)
				l.emb, l.embQtd, l.embValor = &e, l.qtd, precoEmb.Round(num.Casas(precisao.Valores, 4))
				cheio = l.qtd.Mul(precoEmb)
				l.qtd = num.QuantidadeBase(f, campo+"quantidade", l.qtd, e.Fator, cadItens.CasasQtdBase(precisao)) // ROB-125: recusa o que arredonda para zero
				l.valor = e.UnitarioBase(precoEmb, precisao)
				l.unidade = inf.unidade
			}
		}
		l.cheio = cheio.Round(2)
		if !digitado && !achou && l.cheio.IsZero() && l.qtd.IsPositive() && !jaTinha(it.ItemID) {
			propria, err := cadItens.TabelaPropriaTx(ctx, tx, loja)
			if err != nil {
				return nil, t, err
			}
			if propria != nil {
				f.Add(campo+"valor_unit", inf.nome+" não tem preço cadastrado. Informe o preço da linha.")
			}
		}
		l.descValor = l.desc
		if l.descTipo == "percentual" {
			if l.desc.GreaterThan(cem) {
				f.Add(campo+"desconto", "O desconto não pode passar de 100%.")
			}
			l.descValor = cheio.Mul(l.desc).Div(cem)
		}
		l.sub = cheio.Sub(l.descValor).Round(2)
		if l.sub.IsNegative() {
			f.Add(campo+"desconto", "O desconto é maior que o valor da linha.")
		}
		if l.contaNoTotal() { // ORC-03: opcional não aceita aparece, mas não soma
			if l.tipo == "produto" {
				t.produtos = t.produtos.Add(l.sub)
			} else {
				t.servicos = t.servicos.Add(l.sub)
			}
			t.bruto, t.descontos = t.bruto.Add(cheio), t.descontos.Add(l.descValor)
		}
		if it.Fator != "" && !emCaixa {
			f.Add(campo+"fator", "O fator desta embalagem foi alterado no cadastro. Escolha a unidade da linha novamente.")
		}
		if len(it.Lotes) > 0 {
			if l.tipo != "produto" || l.composicao {
				f.Add(campo+"lotes", "Lote aplica-se apenas a produto sem composição (o kit baixa os componentes).")
			} else {
				l.lotes = lotesDaLinha(f, campo, it.Lotes, l.qtd)
			}
		}
		linhas[i] = l
	}
	return linhas, t, nil
}

// lotesDaLinha lê os lotes escolhidos para uma linha; a soma tem de bater com a quantidade (a conferência de que são do produto
// e têm saldo é da baixa). O mesmo lote repetido na linha vira uma entrada só, com a soma (ROB-129).
func lotesDaLinha(f apperr.Fields, campo string, in []LoteEscolhaInput, qtd decimal.Decimal) []movimento.LoteQtd {
	out := make([]movimento.LoteQtd, 0, len(in))
	soma := decimal.Zero
	for i, l := range in {
		campoQtd := fmt.Sprintf("%slotes.%d.quantidade", campo, i)
		q, ok := num.LerQuantidadePositiva(f, campoQtd, l.Quantidade)
		if !ok {
			continue
		}
		soma = soma.Add(q)
		out = append(out, movimento.LoteQtd{LoteID: l.LoteID, Qtd: q})
	}
	if len(out) > 0 && !soma.Equal(qtd) {
		f.Add(campo+"lotes", fmt.Sprintf("A soma dos lotes (%s) precisa ser igual à quantidade (%s).", soma.String(), qtd.String()))
	}
	return movimento.JuntarLotes(out)
}

// precoLinha é o preço resolvido de uma linha: valor, texto de origem e a tabela de onde veio (vazio = a da linha).
type precoLinha struct {
	valor  decimal.Decimal
	origem string
	tabela *uuid.UUID
}

const origemManual = "manual"

// precoDaLinha decide o preço de uma linha de pedido (OE-24). Sem regra de preço ativa na empresa, é o caminho de sempre.
//
// Com regras:
//   - preço marcado como manual (preco_origem = "manual") ou digitado diferente do que a regra e a tabela dariam: vale o digitado
//     e a linha fica marcada como manual (nunca é refeita sozinha);
//   - linha nova sem preço: o da regra que valer, ou o da tabela;
//   - linha nova com preço igual ao da regra: ganha o texto de origem;
//   - linha já gravada (preço igual ao gravado, o que vem de qualquer cliente que devolve o pedido inteiro): se a quantidade, o
//     cliente ou a tabela mudou e a linha não é manual, o preço é resolvido de novo (a regra de hoje, ou o da tabela se nenhuma
//     valer); sem mudança, nada muda (pedido gravado não muda sozinho);
//   - «recalcular preços» refaz todas as linhas, inclusive as manuais.
func precoDaLinha(ctx context.Context, tx pgx.Tx, loja uuid.UUID, rg *regrasDoPedido, i int, it PedidoItemInput, qtd decimal.Decimal, digitado bool, valorDigitado, base decimal.Decimal, jaTinha bool) (struct {
	valor  decimal.Decimal
	origem string
	tabela *uuid.UUID
}, error) {
	var out precoLinha
	ant := antesDaLinha(rg.antes, i, it.ItemID)
	explicitoManual := strings.EqualFold(strings.TrimSpace(it.PrecoOrigem), origemManual)
	if !rg.temRegras {
		out.valor = base
		if digitado {
			out.valor = valorDigitado
			if ant != nil && ant.PrecoOrigem != "" {
				if v, err := decimal.NewFromString(ant.ValorUnit); err == nil && v.Equal(valorDigitado) {
					out.origem = ant.PrecoOrigem
				}
			}
		}
		return out, nil
	}
	resolver := func(tab *uuid.UUID, exige bool) (*cadItens.PrecoResolvido, error) {
		r, err := cadItens.ResolverPrecoTx(ctx, tx, cadItens.ResolverPrecoIn{ItemID: it.ItemID, ClienteID: rg.cliente, Quantidade: qtd, TabelaID: tab, LojaID: &loja, Data: rg.data})
		if err != nil || r.RegraID == nil {
			return nil, err
		}
		if exige {
			if v, err := decimal.NewFromString(r.Valor); err != nil || !v.Equal(valorDigitado) {
				return nil, nil
			}
		}
		return &r, nil
	}
	semRegra := func(o *precoLinha, tab *uuid.UUID, base decimal.Decimal) (precoLinha, error) {
		// nenhuma regra vale: o preço da tabela escolhida; sem tabela escolhida, o da padrão, como a tela faz
		o.valor = base
		if tab == nil {
			b, tabela, achou, err := cadItens.PrecoNaTabela(ctx, tx, it.ItemID, nil)
			if err != nil {
				return *o, err
			}
			if achou {
				o.valor, o.tabela = b, tabela
			}
		}
		return *o, nil
	}
	aplica := func(r *cadItens.PrecoResolvido) {
		out.valor, out.origem, out.tabela = decimal.RequireFromString(r.Valor), r.Origem, r.TabelaID
	}
	switch {
	case rg.recalcular:
		tab, err := rg.tabelaParaRegra(ctx, tx, it, ant)
		if err != nil {
			return out, err
		}
		r, err := resolver(tab, false)
		if err != nil {
			return out, err
		}
		if r != nil {
			aplica(r)
			return out, nil
		}
		return semRegra(&out, tab, base)
	case explicitoManual && digitado:
		out.valor, out.origem = valorDigitado, origemManual
		return out, nil
	case jaTinha && ant != nil && !digitado:
		out.valor = base // sem preço enviado numa edição: a tabela, como sempre foi
		return out, nil
	case ant != nil && digitado:
		antVal := num.DecOuZero(ant.ValorUnit)
		antQtd := num.DecOuZero(ant.Quantidade)
		if !antVal.Equal(valorDigitado) {
			break // o preço foi mexido nesta edição: segue o caminho da linha nova
		}
		if ant.PrecoOrigem == origemManual {
			out.valor, out.origem = valorDigitado, origemManual
			return out, nil
		}
		mudou := !antQtd.Equal(qtd) || !num.IgualPtr(rg.clienteAntes, rg.cliente) || (it.TabelaID != nil && (ant.TabelaID == nil || *ant.TabelaID != *it.TabelaID))
		if !mudou {
			out.valor, out.origem = valorDigitado, ant.PrecoOrigem
			return out, nil
		}
		if ant.PrecoOrigem == "" && !antVal.Equal(base) {
			// preço gravado que nem era o da tabela (digitado antes das regras): conta como manual
			out.valor, out.origem = valorDigitado, origemManual
			return out, nil
		}
		tab, err := rg.tabelaParaRegra(ctx, tx, it, ant)
		if err != nil {
			return out, err
		}
		r, err := resolver(tab, false)
		if err != nil {
			return out, err
		}
		if r != nil {
			aplica(r)
			return out, nil
		}
		return semRegra(&out, tab, base)
	}
	// linha nova (ou preço mexido): a tabela escolhida só vale com as próprias regras
	tab := it.TabelaID
	r, err := resolver(tab, digitado)
	if err != nil {
		return out, err
	}
	if r == nil && digitado && tab != nil {
		// REGRAS-78: com a tabela padrão, o preço igual ao que a venda sem tabela escolhida daria (o do catálogo) também é da regra
		sem, err := rg.tabelaParaRegra(ctx, tx, it, nil)
		if err != nil {
			return out, err
		}
		if sem == nil {
			if r, err = resolver(nil, true); err != nil {
				return out, err
			}
		}
	}
	switch {
	case r != nil:
		aplica(r)
	case digitado:
		out.valor = valorDigitado
		if !valorDigitado.Equal(base) {
			out.origem = origemManual
		}
	default:
		out.valor = base
	}
	return out, nil
}

func antesDaLinha(antes []PedidoItem, i int, item uuid.UUID) *PedidoItem {
	if i < len(antes) && antes[i].ItemID == item {
		return &antes[i]
	}
	for k := range antes {
		if antes[k].ItemID == item {
			return &antes[k]
		}
	}
	return nil
}

// tabelaParaRegra: a tabela explícita só conta quando a pessoa a escolheu (diferente da padrão e não vinda de uma regra);
// senão a regra é procurada na padrão e nas tabelas de uso por regras, como a tela faz.
func (rg *regrasDoPedido) tabelaParaRegra(ctx context.Context, tx pgx.Tx, it PedidoItemInput, ant *PedidoItem) (*uuid.UUID, error) {
	if it.TabelaID == nil {
		return nil, nil
	}
	if !rg.padraoLido {
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM tabelas_preco WHERE padrao LIMIT 1`).Scan(&id); err == nil {
			rg.padrao = &id
		} else if err != pgx.ErrNoRows {
			return nil, err
		}
		rg.padraoLido = true
	}
	if rg.padrao != nil && *rg.padrao == *it.TabelaID {
		return nil, nil
	}
	if ant != nil && ant.PrecoOrigem != "" && ant.PrecoOrigem != origemManual && ant.TabelaID != nil && *ant.TabelaID == *it.TabelaID {
		return nil, nil // a tabela veio da própria regra
	}
	return it.TabelaID, nil
}

// regrasDoPedido é o contexto que as regras de preço (OE-24) precisam: o cliente (e o de antes, na edição), a data do documento,
// se há regra ativa na empresa e se a edição pediu «recalcular preços». antes são as linhas já gravadas (na edição).
type regrasDoPedido struct {
	cliente, clienteAntes *uuid.UUID
	data                  string
	recalcular            bool
	temRegras             bool
	antes                 []PedidoItem
	caixas                []PedidoItem // fator-61b: linhas gravadas de onde pode vir a caixa de uma linha
	padrao                *uuid.UUID
	padraoLido            bool
}

func antesItens(p *Pedido) []PedidoItem {
	if p == nil {
		return nil
	}
	return p.Itens
}

// conferirTabelasDaLoja recusa a tabela de preço que não vale na loja do documento (TROCA-LOJA-63: a escolhida numa tela de outra
// loja gravaria o preço dela). A que já está numa linha gravada, ou no documento de origem, continua.
func conferirTabelasDaLoja(ctx context.Context, tx pgx.Tx, f apperr.Fields, loja uuid.UUID, itens []PedidoItemInput, antes []PedidoItem) error {
	ids := []uuid.UUID{}
	for _, it := range itens {
		if it.TabelaID != nil && !slices.ContainsFunc(antes, func(a PedidoItem) bool { return a.TabelaID != nil && *a.TabelaID == *it.TabelaID }) {
			ids = append(ids, *it.TabelaID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT t.id, t.nome FROM tabelas_preco t WHERE t.id = ANY($1) AND NOT `+tabelaNaLojaSQL("t", "$2"), ids, loja)
	if err != nil {
		return err
	}
	fora := map[uuid.UUID]string{}
	var id uuid.UUID
	var nome string
	if _, err := pgx.ForEachRow(rows, []any{&id, &nome}, func() error { fora[id] = nome; return nil }); err != nil {
		return err
	}
	for i, it := range itens {
		if it.TabelaID == nil {
			continue
		}
		if nome, ok := fora[*it.TabelaID]; ok {
			f.Add(fmt.Sprintf("itens.%d.tabela_id", i), "A tabela de preço «"+nome+"» não está disponível na loja deste pedido. Selecione outra tabela de preço.")
		}
	}
	return nil
}

// aceitoOuNulo é o valor de opcional_aceito a gravar: só a linha opcional guarda a escolha (o CHECK da tabela exige).
func aceitoOuNulo(l linha) any {
	if !l.opcional || l.aceito == nil {
		return nil
	}
	return *l.aceito
}

// garantiaDaLinha (GAR-01) é o fim da garantia de uma linha de venda: a data da venda mais o prazo do item. Uma linha que já tinha
// garantia gravada, igual e na mesma data, a mantém (quem chama): mudar o prazo do item depois não muda a venda antiga. Sem prazo, não há garantia.
func garantiaDaLinha(venda time.Time, meses int) *time.Time {
	if meses <= 0 {
		return nil
	}
	t := br.SomarMeses(venda, meses)
	return &t
}

// linhaIgual acha, entre as linhas já gravadas da venda, a que é a mesma da linha nova (mesmo item, quantidade e lotes), na mesma data
// da venda e ainda não casada; não depende da posição, então reordenar as linhas não troca a garantia. -1 = linha nova.
func linhaIgual(antes *Pedido, data string, l linha, usadas map[int]bool) int {
	if antes == nil || antes.DataVenda != data {
		return -1
	}
	for j, it := range antes.Itens {
		if !usadas[j] && mesmaLinha(it, l) {
			return j
		}
	}
	return -1
}

// gravarGarantiasDaVenda (GAR-01) grava o fim da garantia de todas as linhas de um orçamento que acabou de virar venda, pela data da
// venda e pelo prazo que cada item tem hoje (a mesma conta de quem salva a venda).
func gravarGarantiasDaVenda(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT x.ordem, p.data_venda, coalesce(i.garantia_meses, (SELECT y.garantia_meses FROM itens y WHERE y.id = i.pai_id), 0)
		FROM pedido_itens x JOIN pedidos p ON p.id = x.pedido_id JOIN itens i ON i.id = x.item_id
		WHERE x.pedido_id = $1 AND x.tipo = 'produto' AND p.data_venda IS NOT NULL`, pedido)
	if err != nil {
		return err
	}
	type g struct {
		ordem int
		venda time.Time
		meses int
	}
	lista, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (g, error) {
		var x g
		err := r.Scan(&x.ordem, &x.venda, &x.meses)
		return x, err
	})
	if err != nil {
		return err
	}
	for _, x := range lista {
		if ate := garantiaDaLinha(x.venda, x.meses); ate != nil {
			if _, err := tx.Exec(ctx, `UPDATE pedido_itens SET garantia_ate = $3 WHERE pedido_id = $1 AND ordem = $2`, pedido, x.ordem, *ate); err != nil {
				return err
			}
		}
	}
	return nil
}
