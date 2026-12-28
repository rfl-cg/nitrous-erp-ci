package vendas

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	cadItens "nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Limites de venda (PERM-09/10, docs/modulos/permissoes-v2.md §10): este é o único lugar em que o pedido é conferido contra os limites da
// pessoa (o cálculo é acesso.Avaliar). HTTP, MCP, app de campo e conversa gravam pelo mesmo service. Em compat nada é lido (regra 11).
// Orçamento só avisa; a venda (e a conversão do orçamento) barra. Dentro da faixa de aprovação vale o código de gerente ou a aprovação do
// pedido; acima do teto nada libera. Vendas que já aconteceram fora (importadas, canais) não são conferidas.

// chavesDoPedido são as chaves que o pedido consulta.
var chavesDoPedido = []string{
	"vendas.editar_apos_venda_h", "vendas.cancelar_janela_h",
	acesso.DescontoMensal, acesso.VendaDiaria,
	"credito.vender_cliente_bloqueado", "credito.dias_atraso_max", "credito.exceder_limite_valor", "credito.venda_prazo_sem_limite",
	acesso.LimiteDescontoItem, acesso.LimitePrecoMinCusto, acesso.LimitePrecoMinTabelaPct, acesso.LimitePrecoMinTabela, acesso.LimiteEditarPreco,
	acesso.LimiteTabelas, acesso.LimiteFormas, acesso.LimiteParcelasMax, acesso.LimitePrazoMax, acesso.LimitePrazoMedio, acesso.LimiteEntradaMin,
	acesso.LimitePedidoMinimo, acesso.LimiteValorMaxPedido,
}

// aprovacaoDoLimite é o ponto único por onde as vendas perguntam se o que passa do limite já foi aprovado. Hoje responde a alçada de venda
// (a mesma máquina de estados); o PERM-13 troca só esta função.
var aprovacaoDoLimite = aprovacao.CobrirLimite

func init() {
	aprovacao.ExcedeLimiteVenda = excedeLimiteDoPedido
}

// foraDosLimites: venda que é fato consumado fora do sistema.
func foraDosLimites(ctx context.Context, importado bool) bool {
	return importado || ctx.Value(semAlcadaChave{}) != nil || importacaoExterna(ctx)
}

func carregarLimitesDoPedido(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (*acesso.LimitesDoDocumento, error) {
	l, err := acesso.LimitesVenda(ctx, tx, loja, chavesDoPedido)
	if err != nil || !l.Configurado() {
		return nil, err
	}
	return l, nil
}

type limitesDoSalvar struct {
	etapa, codigo string
	loja          uuid.UUID
	antes         *Pedido
	importado     bool
	linhas        []linha
	parcelas      []parc
	data          *time.Time
	total         decimal.Decimal
	descontoGeral decimal.Decimal
	credito       *sessaoCredito
}

// conferirLimitesDoPedido confere o pedido que está sendo gravado: na venda põe os erros por campo em f (todos de uma vez); no orçamento
// devolve o aviso. Na edição de uma venda só vale o que piorou (pedido já gravado não é reavaliado).
func conferirLimitesDoPedido(ctx context.Context, tx pgx.Tx, f apperr.Fields, p limitesDoSalvar) (aviso string, err error) {
	if foraDosLimites(ctx, p.importado) || p.data == nil {
		return "", nil
	}
	lim, err := carregarLimitesDoPedido(ctx, tx, p.loja)
	if err != nil || lim == nil {
		return "", err
	}
	doc := docDasLinhas(ctx, p.linhas, p.descontoGeral, p.total)
	for i, pc := range p.parcelas {
		doc.Parcelas = append(doc.Parcelas, acesso.ParcelaDoc{Indice: i, Dias: diasEntre(*p.data, pc.venc), Valor: pc.valor, Forma: pc.forma})
	}
	if err := pisos(ctx, tx, lim, &doc); err != nil {
		return "", err
	}
	excessos := lim.Avaliar(doc)
	if p.etapa == Venda && p.antes != nil && p.antes.Etapa == Venda && len(excessos) > 0 {
		antes, err := docDoPedido(ctx, tx, *p.antes, p.antes.DataVenda)
		if err != nil {
			return "", err
		}
		if err := pisos(ctx, tx, lim, &antes); err != nil {
			return "", err
		}
		excessos = acesso.Piora(lim.Avaliar(antes), excessos)
	}
	// PERM-16b: o que o crédito paga não pede o gerente; no orçamento, só o que chega do campo reserva (o resto segue como aviso)
	if strings.TrimSpace(p.codigo) == "" && (p.etapa == Venda || ctx.Value(chegadaDoCampo{}) != nil) {
		excessos = p.credito.tirarItens(excessos)
	}
	if len(excessos) == 0 {
		return "", nil
	}
	if p.etapa == Orcamento {
		return avisoDeAprovacao(excessos), nil
	}
	codigo := strings.TrimSpace(p.codigo)
	valido := codigo != "" && codigoGerenteValido(ctx, codigo)
	var liberadas []string
	pede := false
	for _, e := range excessos {
		switch {
		case e.Faixa == acesso.FaixaNegado:
			f.Add(e.Campo, e.Msg+" A aprovação não autoriza este valor.")
		case valido:
			liberadas = append(liberadas, e.Chave)
		default:
			pede = true
			msg := e.Msg + " " + pecaGerente(ctx)
			if e.Chave == acesso.LimiteDescontoItem {
				msg += p.credito.complemento()
			}
			f.Add(e.Campo, msg)
		}
	}
	if pede {
		if codigo != "" {
			f.Add("codigo_gerente", "Código de gerente inválido.")
		}
		anotarExigencia(ctx, apperr.CodigoGerenteExigido)
	}
	if len(liberadas) > 0 {
		registrarLiberacao(ctx, LibLimite, liberadas...)
	}
	return "", nil
}

// conferirLimitesDaConversao recheca o orçamento que vira venda, com os limites de quem converte e a data de hoje. A aprovação do pedido
// (alçada de venda) libera a faixa de aprovação; o código de gerente também.
func conferirLimitesDaConversao(ctx context.Context, tx pgx.Tx, p Pedido, codigo string, cancelada bool) error {
	if foraDosLimites(ctx, p.Importado) {
		return nil
	}
	lim, excessos, err := excessosDoPedido(ctx, tx, p, br.HojeData())
	if err != nil {
		return err
	}
	// PERM-16b: os créditos travam antes do saldo acumulado (mesma ordem do salvar)
	cred, err := creditoDaConversao(ctx, tx, p)
	if err != nil {
		return err
	}
	acumulados, err := consumosPedido(ctx, tx, p, lim, false)
	excessos = append(excessos, acumulados...)
	if err != nil {
		return err
	}
	codigo = strings.TrimSpace(codigo)
	var aprovado *bool
	aprovacaoCobre := func() (bool, error) { // uma vez só: conferir consome a aprovação
		if aprovado == nil {
			ok, err := aprovacaoDoLimite(ctx, tx, p.LojaID, p.ID, num.DecOuZero(p.Total), descontoPct(p))
			if err != nil {
				return false, err
			}
			aprovado = &ok
		}
		return *aprovado, nil
	}
	if cred != nil {
		_, desconto := descontoValores(p)
		excessos = cred.naConversao(excessos, desconto)
		// o que a aprovação do pedido cobre não gasta saldo novo
		if codigo == "" && slices.ContainsFunc(excessos, func(e acesso.Excesso) bool { return e.Faixa == acesso.FaixaAprovacao }) {
			ok, err := aprovacaoCobre()
			if err != nil {
				return err
			}
			if ok {
				cred.aprovado = true
			} else {
				if excessos, err = cred.pagosPeloSaldo(ctx, tx, p, excessos); err != nil {
					return err
				}
			}
		}
	}
	if len(excessos) == 0 {
		return cred.fecharConversao(ctx, tx, p, cancelada)
	}
	f := apperr.Fields{}
	var pendentes []acesso.Excesso
	for _, e := range excessos {
		if e.Faixa == acesso.FaixaNegado {
			f.Add(e.Campo, e.Msg+" A aprovação não autoriza este valor.")
			continue
		}
		pendentes = append(pendentes, e)
	}
	negado := len(f) > 0
	switch {
	case len(pendentes) == 0:
	case codigo != "" && codigoGerenteValido(ctx, codigo):
		chaves := make([]string, 0, len(pendentes))
		for _, e := range pendentes {
			chaves = append(chaves, e.Chave)
		}
		registrarLiberacao(ctx, LibLimite, chaves...)
	default:
		coberto, err := aprovacaoCobre()
		if err != nil {
			return err
		}
		if coberto {
			if cred != nil {
				cred.aprovado = true
			}
			break
		}
		for _, e := range pendentes {
			f.Add(e.Campo, e.Msg)
		}
		msg := "Este orçamento excede os seus limites: solicite a aprovação do pedido"
		if authctx.Atual(ctx).Tipo != "chave_api" {
			msg += " ou o código de gerente"
		}
		if codigo != "" {
			msg = "Código de gerente inválido."
		}
		msg += "."
		if m, err := aprovacao.Mudou(ctx, tx, p.ID, aprovacao.Venda); err != nil {
			return err
		} else if m != "" && codigo == "" {
			msg = m + ". " + msg
		}
		f.Add("codigo_gerente", msg)
	}
	if len(f) == 0 {
		return cred.fecharConversao(ctx, tx, p, cancelada)
	}
	if negado && len(pendentes) == 0 {
		return f.Err()
	}
	return aprovacao.ComDocumento(apperr.InvalidCode(apperr.CodigoGerenteExigido, f), p.ID, aprovacao.Venda)
}

func excessosDoPedido(ctx context.Context, tx pgx.Tx, p Pedido, data time.Time) (*acesso.LimitesDoDocumento, []acesso.Excesso, error) {
	lim, err := carregarLimitesDoPedido(ctx, tx, p.LojaID)
	if err != nil || lim == nil {
		return nil, nil, err
	}
	doc, err := docDoPedido(ctx, tx, p, data.Format(time.DateOnly))
	if err != nil {
		return nil, nil, err
	}
	if err := pisos(ctx, tx, lim, &doc); err != nil {
		return nil, nil, err
	}
	return lim, lim.Avaliar(doc), nil
}

// excedeLimiteDoPedido responde à alçada: o pedido, visto pela pessoa (quem pediu a aprovação), passa de algum limite que a aprovação
// pode liberar.
func excedeLimiteDoPedido(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (bool, error) {
	p, err := obterPedido(ctx, tx, pedido, false)
	if err != nil {
		return false, err
	}
	if foraDosLimites(ctx, p.Importado) {
		return false, nil
	}
	data := br.HojeData()
	if d, ok := br.DataISO(p.DataVenda); ok && p.Etapa == Venda {
		data = d
	}
	lim, excessos, err := excessosDoPedido(ctx, tx, p, data)
	if err == nil && p.Etapa == Orcamento && lim != nil {
		acumulados, e := avaliarConsumos(ctx, tx, p, lim, false, func(n acesso.LimiteEfetivo, v decimal.Decimal) (*acesso.Excesso, error) {
			return consumo.Prever(ctx, tx, n, v)
		})
		if e != nil {
			return false, e
		}
		excessos = append(excessos, acumulados...)
	}
	if err == nil {
		excessos, err = semOsPagosPeloCredito(ctx, tx, p, excessos)
	}
	return slices.ContainsFunc(excessos, func(e acesso.Excesso) bool { return e.Faixa == acesso.FaixaAprovacao }), err
}

func diasEntre(de, ate time.Time) int { return int(ate.Sub(de).Round(24*time.Hour) / (24 * time.Hour)) }

// fatorDoRateio é o que sobra de cada linha depois do desconto geral.
func fatorDoRateio(soma, descontoGeral decimal.Decimal) decimal.Decimal {
	return fatorDescontoGeral(soma, descontoGeral)
}

func docDasLinhas(ctx context.Context, linhas []linha, descontoGeral, total decimal.Decimal) acesso.DocVenda {
	d := acesso.DocVenda{Total: total, VeCusto: perms.PodeVerCustos(ctx)}
	soma := decimal.Zero
	for _, l := range linhas {
		if l.contaNoTotal() {
			soma = soma.Add(l.sub)
		}
	}
	fator := fatorDoRateio(soma, descontoGeral)
	for i, l := range linhas {
		if !l.contaNoTotal() {
			continue
		}
		d.Linhas = append(d.Linhas, acesso.LinhaDoc{Indice: i, Item: l.itemID, Qtd: l.qtd, Cheio: l.cheio, Preco: l.valor, Lista: l.lista, Desconto: l.descValor,
			Fator: fator, Custo: l.custo, Tabela: l.tabela, PrecoEditado: l.mudouPreco && (l.origem == "" || l.origem == origemManual)})
	}
	return d
}

// docDoPedido monta o documento de um pedido gravado (conversão, aprovação e o «antes» de uma edição). O preço de lista é o de hoje da
// tabela da linha (ou o da própria linha, quando veio de uma regra de preço).
func docDoPedido(ctx context.Context, tx pgx.Tx, p Pedido, data string) (acesso.DocVenda, error) {
	base, _ := br.DataISO(data)
	d := acesso.DocVenda{Total: num.DecOuZero(p.Total), VeCusto: perms.PodeVerCustos(ctx)}
	var itensIDs []uuid.UUID
	var tabelas, embalagens []*uuid.UUID
	soma := decimal.Zero
	for _, it := range p.Itens {
		itensIDs, tabelas, embalagens = append(itensIDs, it.ItemID), append(tabelas, it.TabelaID), append(embalagens, it.EmbalagemID)
		if it.contaNoTotal() {
			soma = soma.Add(num.DecOuZero(it.Subtotal))
		}
	}
	listas := make([]decimal.Decimal, len(p.Itens))
	caixas := make([]cadItens.EmbalagemLinha, len(p.Itens)) // embalagem com preço próprio, como o cadastro está hoje
	custos := make([]decimal.Decimal, len(p.Itens))
	rows, err := tx.Query(ctx, `SELECT x.n, coalesce(`+cadItens.PrecoNaTabelaSQL("x.item", "x.tabela")+`, i.valor_venda, 0),
			e.preco_venda, e.fator, coalesce(pi.custo_unit, 0)
		FROM unnest($1::uuid[], $2::uuid[], $3::uuid[]) WITH ORDINALITY x(item, tabela, embalagem, n) JOIN itens i ON i.id = x.item
		LEFT JOIN item_embalagens e ON e.id = x.embalagem
		LEFT JOIN pedido_itens pi ON pi.pedido_id = $4 AND pi.ordem = x.n`, itensIDs, tabelas, embalagens, p.ID)
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var n int
		var lista, custo decimal.Decimal
		var preco, fator *decimal.Decimal
		if err := rows.Scan(&n, &lista, &preco, &fator, &custo); err != nil {
			rows.Close()
			return d, err
		}
		listas[n-1], custos[n-1] = lista, custo
		if preco != nil && fator != nil {
			caixas[n-1] = cadItens.EmbalagemLinha{Preco: preco, Fator: *fator}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return d, err
	}
	fator := fatorDoRateio(soma, num.DecOuZero(p.DescontoValor))
	for i, it := range p.Itens {
		if !it.contaNoTotal() {
			continue
		}
		qtd, valor := num.DecOuZero(it.Quantidade), num.DecOuZero(it.ValorUnit)
		cheio := qtd.Mul(valor)
		if it.EmCaixa() {
			cheio = num.DecOuZero(it.EmbalagemQuantidade).Mul(num.DecOuZero(it.EmbalagemValor))
		}
		cheio = cheio.Round(2)
		manual := decimal.Max(cheio.Sub(num.DecOuZero(it.Subtotal)).Sub(num.DecOuZero(it.DescontoPromocao)).Sub(num.DecOuZero(it.DescontoCupom)), decimal.Zero)
		lista := listas[i]
		if e := caixas[i]; e.Preco != nil { // o preço próprio vale na caixa em que a linha foi salva (fator-61b)
			e = e.NaCaixaGravada(num.DecOuZero(it.EmbalagemFator), lista)
			lista = e.Preco.Div(e.Fator)
		}
		if it.PrecoOrigem != "" && it.PrecoOrigem != origemManual {
			lista = valor
		}
		d.Linhas = append(d.Linhas, acesso.LinhaDoc{Indice: i, Item: it.ItemID, Qtd: qtd, Cheio: cheio, Preco: valor, Lista: lista, Desconto: manual, Fator: fator,
			Custo: custos[i], Tabela: it.TabelaID, PrecoEditado: it.PrecoOrigem == origemManual || it.PrecoOrigem == "" && !valor.Equal(lista)})
	}
	for i, pc := range p.Parcelas {
		venc, ok := br.DataISO(pc.Vencimento)
		if !ok {
			continue
		}
		d.Parcelas = append(d.Parcelas, acesso.ParcelaDoc{Indice: i, Dias: diasEntre(base, venc), Valor: num.DecOuZero(pc.Valor), Forma: pc.FormaID})
	}
	return d, nil
}

// pisos põe em cada linha o preço nas tabelas do piso «não abaixo da tabela» (uma consulta só).
func pisos(ctx context.Context, tx pgx.Tx, lim *acesso.LimitesDoDocumento, d *acesso.DocVenda) error {
	piso := lim.Piso()
	if piso == nil || len(d.Linhas) == 0 {
		return nil
	}
	itensIDs := make([]uuid.UUID, len(d.Linhas))
	for i, l := range d.Linhas {
		itensIDs[i] = l.Item
	}
	rows, err := tx.Query(ctx, `SELECT item_id, tabela_id, valor FROM item_precos WHERE item_id = ANY($1) AND tabela_id = ANY($2)`,
		itensIDs, append(slices.Clone(piso.Base), piso.Tetos...))
	if err != nil {
		return err
	}
	type chave struct{ item, tabela uuid.UUID }
	precos := map[chave]decimal.Decimal{}
	for rows.Next() {
		var k chave
		var v decimal.Decimal
		if err := rows.Scan(&k.item, &k.tabela, &v); err != nil {
			rows.Close()
			return err
		}
		precos[k] = v
	}
	rows.Close()
	for i := range d.Linhas {
		l := &d.Linhas[i]
		for _, t := range piso.Base {
			if v, ok := precos[chave{l.Item, t}]; ok {
				l.PisoBase = append(l.PisoBase, v)
			}
		}
		for _, t := range piso.Tetos {
			if v, ok := precos[chave{l.Item, t}]; ok {
				l.PisoTeto = append(l.PisoTeto, v)
			}
		}
	}
	return rows.Err()
}

// avisoDeAprovacao resume, no orçamento, o que vai precisar de aprovação (ou não vai poder) para virar venda.
func avisoDeAprovacao(excessos []acesso.Excesso) string {
	var msgs []string
	negado := false
	for _, e := range excessos {
		m := e.Msg
		if e.Linha >= 0 {
			m = fmt.Sprintf("Item %d: %s", e.Linha+1, m)
		}
		if !slices.Contains(msgs, m) {
			msgs = append(msgs, m)
		}
		negado = negado || e.Faixa == acesso.FaixaNegado
	}
	if len(msgs) > 4 {
		msgs = append(msgs[:4], fmt.Sprintf("e mais %d.", len(msgs)-4))
	}
	inicio := "Este orçamento exigirá aprovação para ser convertido em venda. "
	if negado {
		inicio = "Nas condições atuais, este orçamento não pode ser convertido em venda. "
	}
	return inicio + strings.Join(msgs, " ")
}

func janelaVenda(ctx context.Context, tx pgx.Tx, p Pedido, cancelar bool) error {
	if p.Importado || p.Etapa != Venda {
		return nil
	}
	inicio := p.CriadoEm
	if p.ConvertidoEm != nil {
		inicio = *p.ConvertidoEm
	}
	chave := "vendas.editar_apos_venda_h"
	if cancelar {
		chave = "vendas.cancelar_janela_h"
	}
	l, err := carregarLimitesDoPedido(ctx, tx, p.LojaID)
	if err != nil {
		return err
	}
	return l.ConferirMedidas(ctx, tx, p.LojaID, p.ID, acesso.Valor(chave, acesso.Horas(inicio, time.Now())))
}
