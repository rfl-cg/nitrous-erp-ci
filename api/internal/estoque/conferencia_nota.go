package estoque

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ---------- COM-03: conferência em três vias na entrada por XML ----------
// Pedido de compra × nota (XML) × recebimento. A conferência só informa: a importação nunca é barrada por divergência
// (regra 11) e nada é gravado. A mesma função serve a tela (LerXML) e a ferramenta MCP (ConferirXML).

const (
	PoliticaNotaPedida   = "pedida"   // a nota é conferida pela quantidade pedida (padrão)
	PoliticaNotaRecebida = "recebida" // a nota é conferida pelo que já foi recebido, quando a linha já teve recebimento
)

const (
	DivQuantidade = "quantidade"    // quantidade da nota diferente da conferida (pedida ou recebida)
	DivPreco      = "preco"         // preço unitário da nota diferente do pedido
	DivFaltando   = "item_faltando" // o pedido tem o item e a nota não
	DivAMais      = "item_a_mais"   // a nota traz um item que o pedido não tem
	DivRecebido   = "recebido"      // a nota difere do que já foi recebido (informativo na política «pedida»)
)

type LinhaConferenciaNota struct {
	ItemID           *uuid.UUID `json:"item_id" doc:"Produto do cadastro (vazio = item da nota sem cadastro)"`
	Nome             string     `json:"nome"`
	Pedido           string     `json:"pedido" doc:"Quantidade pedida, na unidade de estoque (vazio = o pedido não tem o item)"`
	Nota             string     `json:"nota" doc:"Quantidade da nota, na unidade de estoque (vazio = a nota não tem o item)"`
	Recebido         string     `json:"recebido" doc:"Quantidade já recebida do pedido, na unidade de estoque"`
	PrecoPedido      string     `json:"preco_pedido" doc:"Custo unitário do pedido (já com o desconto da linha), na unidade de estoque"`
	PrecoNota        string     `json:"preco_nota" doc:"Valor unitário da nota, na unidade de estoque: (vProd − vDesc do item) ÷ quantidade, comparável ao custo do pedido já com o desconto da linha. Só para mostrar: a divergência de preço compara o total da linha"`
	Divergencias     []string   `json:"divergencias" doc:"quantidade, preco, item_faltando, item_a_mais ou recebido; vazio = a linha bate"`
	DentroTolerancia bool       `json:"dentro_tolerancia" doc:"REC-02: a nota traz mais que o pedido, mas dentro da tolerância de recebimento da empresa (não conta como divergência)"`
}

type PedidoCandidatoNota struct {
	ID       uuid.UUID `json:"id"`
	Numero   int64     `json:"numero"`
	Data     string    `json:"data"`
	Total    string    `json:"total"`
	Situacao string    `json:"situacao"`
	EmComum  int       `json:"em_comum" doc:"Quantos itens da nota estão neste pedido"`
}

type ConferenciaNota struct {
	Politica         string                 `json:"politica" enum:"pedida,recebida" doc:"Pelo que a nota é conferida (configuração da empresa)"`
	ToleranciaPct    string                 `json:"tolerancia_pct" doc:"REC-02: tolerância de recebimento da empresa, em %"`
	PedidoID         *uuid.UUID             `json:"pedido_id" doc:"Pedido de compra conferido (vazio = não há pedido aberto que bata com a nota)"`
	PedidoNumero     *int64                 `json:"pedido_numero"`
	PedidoData       string                 `json:"pedido_data"`
	PedidoTotalItens string                 `json:"pedido_total_itens" doc:"Total dos itens do pedido"`
	NotaTotalItens   string                 `json:"nota_total_itens" doc:"Soma dos vProd dos itens da nota"`
	TotalDivergente  bool                   `json:"total_divergente"`
	Divergencias     int                    `json:"divergencias" doc:"Quantas linhas divergem (mais o total, se divergir). 0 = a nota bate com o pedido"`
	Linhas           []LinhaConferenciaNota `json:"linhas"`
	Candidatos       []PedidoCandidatoNota  `json:"candidatos" doc:"Outros pedidos abertos do fornecedor com itens da nota, para vincular a outro"`
	Mensagem         string                 `json:"mensagem" doc:"Resumo em português; avisa e deixa seguir, nunca bloqueia"`
}

// agregado de um item (nota ou pedido), sempre na unidade de estoque
type somaNota struct {
	itemID   *uuid.UUID
	nome     string
	qtd, val decimal.Decimal
}

func chaveNota(itemID *uuid.UUID, codigo string) string {
	if itemID != nil {
		return itemID.String()
	}
	return "x:" + codigo
}

func (a *somaNota) preco() decimal.Decimal {
	if !a.qtd.IsPositive() {
		return decimal.Zero
	}
	return a.val.Div(a.qtd).Round(4)
}

func umSeVazio(d decimal.Decimal) decimal.Decimal {
	if d.IsPositive() {
		return d
	}
	return decimal.NewFromInt(1)
}

// notaPorItem soma as linhas da nota por produto (a nota com rastro vem em várias linhas por lote).
func notaPorItem(itens []ItemXML) (map[string]*somaNota, []string) {
	m, ordem := map[string]*somaNota{}, []string{}
	for _, it := range itens {
		k := chaveNota(it.ItemID, it.Codigo)
		a := m[k]
		if a == nil {
			a = &somaNota{itemID: it.ItemID, nome: it.Nome}
			if it.ItemNome != "" {
				a.nome = it.ItemNome
			}
			m[k] = a
			ordem = append(ordem, k)
		}
		q := num.DecOuZero(it.Quantidade).Mul(umSeVazio(num.DecOuZero(it.EmbalagemFator)))
		a.qtd = a.qtd.Add(q)
		a.val = a.val.Add(num.DecOuZero(it.ValorNota)).Sub(num.DecOuZero(it.DescontoNota))
	}
	return m, ordem
}

type pedidoPorItem struct {
	somaNota
	recebido decimal.Decimal
}

func pedidoItens(c Compra) (map[string]*pedidoPorItem, []string) {
	m, ordem := map[string]*pedidoPorItem{}, []string{}
	for _, it := range c.Itens {
		if it.Tipo != "produto" || it.UsoConsumo {
			continue
		}
		id := it.ItemID
		k := chaveNota(&id, "")
		a := m[k]
		if a == nil {
			a = &pedidoPorItem{somaNota: somaNota{itemID: &id, nome: it.Nome}}
			m[k] = a
			ordem = append(ordem, k)
		}
		fator := umSeVazio(num.DecOuZero(it.Fator))
		a.qtd = a.qtd.Add(num.DecOuZero(it.Quantidade).Mul(fator))
		a.val = a.val.Add(num.DecOuZero(it.Subtotal))
		a.recebido = a.recebido.Add(num.DecOuZero(it.Recebida).Mul(fator))
	}
	return m, ordem
}

// pedidosAbertosDoFornecedor lista os pedidos de produtos da loja que ainda não têm nota ligada, os mais novos primeiro.
func pedidosAbertosDoFornecedor(ctx context.Context, tx pgx.Tx, fornecedor uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT c.id FROM compras c JOIN situacoes_compra s ON s.id = c.situacao_id
		WHERE c.fornecedor_id = $1 AND c.tipo = 'produto' AND c.loja_id = $2 AND c.deleted_at IS NULL AND s.exibir_listagem
		  AND coalesce(c.nfe_chave, '') = ''
		ORDER BY (NOT c.estoque_lancado AND EXISTS (SELECT 1 FROM compra_itens i WHERE i.compra_id = c.id AND i.tipo = 'produto' AND i.qtd_recebida < i.quantidade)) DESC,
		         c.data_emissao DESC, c.numero DESC LIMIT 10`, fornecedor, authctx.Atual(ctx).LojaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// conferirNota compara a nota lida (CompraXML) com o pedido de compra. Sem pedidoID, procura sozinho o pedido aberto do fornecedor
// com mais itens em comum; com pedidoID, usa esse (recusa o de outro fornecedor). Falha na busca automática vira só um aviso.
func conferirNota(ctx context.Context, tx pgx.Tx, x CompraXML, pedidoID *uuid.UUID) (*ConferenciaNota, error) {
	cfg, err := lerConfig(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := &ConferenciaNota{Politica: cfg.conferenciaNota(), ToleranciaPct: cfg.toleranciaPct().String(), Linhas: []LinhaConferenciaNota{}, Candidatos: []PedidoCandidatoNota{}}
	nota, ordemNota := notaPorItem(x.Itens)
	soma := decimal.Zero
	for _, a := range nota {
		soma = soma.Add(a.val)
	}
	out.NotaTotalItens = s2(soma)

	var escolhido *Compra
	if pedidoID != nil {
		c, err := obterCompra(ctx, tx, *pedidoID, false)
		if err != nil {
			return nil, err
		}
		if c.Tipo != "produto" || (x.Fornecedor.ID != nil && c.FornecedorID != *x.Fornecedor.ID) {
			return nil, apperr.InvalidMsg("O pedido de compra informado não é deste fornecedor.")
		}
		escolhido = &c
	}
	if x.Fornecedor.ID != nil {
		ids, err := pedidosAbertosDoFornecedor(ctx, tx, *x.Fornecedor.ID)
		if err != nil && pedidoID == nil {
			out.Mensagem = "Não foi possível procurar o pedido de compra agora; a nota pode ser importada normalmente."
			return out, nil
		}
		var melhor *Compra
		melhorN := 0
		for _, id := range ids {
			c, err := obterCompra(ctx, tx, id, false)
			if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
				continue // apagado entre a lista e a leitura
			} else if err != nil {
				return nil, err // qualquer outro erro: a transação pode estar abortada, não segue
			}
			if c.QuantidadesOcultas {
				continue
			}
			itens, _ := pedidoItens(c)
			comum := 0
			for k := range nota {
				if itens[k] != nil {
					comum++
				}
			}
			if comum == 0 {
				continue
			}
			out.Candidatos = append(out.Candidatos, PedidoCandidatoNota{ID: c.ID, Numero: c.Numero, Data: c.DataEmissao, Total: c.TotalItens, Situacao: c.Situacao.Nome, EmComum: comum})
			if melhor == nil || comum > melhorN {
				cc := c
				melhor, melhorN = &cc, comum
			}
		}
		sort.SliceStable(out.Candidatos, func(i, j int) bool { return out.Candidatos[i].EmComum > out.Candidatos[j].EmComum })
		if escolhido == nil {
			escolhido = melhor
		}
	}
	if escolhido == nil {
		out.Mensagem = "Nenhum pedido de compra aberto deste fornecedor tem itens desta nota. A nota pode ser importada normalmente."
		return out, nil
	}
	if escolhido.QuantidadesOcultas {
		out.PedidoID, out.PedidoNumero = &escolhido.ID, &escolhido.Numero
		out.Mensagem = "A loja confere o recebimento às cegas: as quantidades do pedido não aparecem aqui."
		return out, nil
	}
	prec, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return nil, err
	}
	casas := num.Casas(prec.Quantidades, 3)
	tol := cfg.toleranciaPct()

	pedido, ordemPedido := pedidoItens(*escolhido)
	out.PedidoID, out.PedidoNumero, out.PedidoData = &escolhido.ID, &escolhido.Numero, escolhido.DataEmissao
	out.PedidoTotalItens = escolhido.TotalItens
	centavo := decimal.New(1, -2)
	out.TotalDivergente = num.DecOuZero(escolhido.TotalItens).Sub(soma).Abs().GreaterThan(centavo)

	linha := func(k string) LinhaConferenciaNota {
		n, p := nota[k], pedido[k]
		l := LinhaConferenciaNota{Divergencias: []string{}}
		switch {
		case n != nil:
			l.ItemID, l.Nome = n.itemID, n.nome
		case p != nil:
			l.ItemID, l.Nome = p.itemID, p.nome
		}
		if p != nil {
			l.Pedido, l.Recebido, l.PrecoPedido = p.qtd.String(), p.recebido.String(), p.preco().String()
		}
		if n != nil {
			l.Nota, l.PrecoNota = n.qtd.String(), n.preco().String()
		}
		switch {
		case p == nil:
			l.Divergencias = append(l.Divergencias, DivAMais)
			return l
		case n == nil:
			l.Divergencias = append(l.Divergencias, DivFaltando)
			return l
		}
		base := p.qtd // política «pedida»
		if out.Politica == PoliticaNotaRecebida && p.recebido.IsPositive() {
			base = p.recebido
		}
		switch {
		case n.qtd.Equal(base):
		case n.qtd.GreaterThan(base) && out.Politica == PoliticaNotaPedida &&
			n.qtd.LessThanOrEqual(linhaReceb{pedido: p.qtd}.maximo(tol, casas)):
			l.DentroTolerancia = true // REC-02: mais que o pedido, mas dentro da tolerância
		default:
			l.Divergencias = append(l.Divergencias, DivQuantidade)
		}
		if p.recebido.IsPositive() && !n.qtd.Equal(p.recebido) && out.Politica == PoliticaNotaPedida {
			l.Divergencias = append(l.Divergencias, DivRecebido)
		}
		// preço: o total da linha da nota contra o do pedido na mesma quantidade (sem arredondar o unitário, para item barato não esconder erro)
		if p.qtd.IsPositive() && p.val.Mul(n.qtd).Div(p.qtd).Sub(n.val).Abs().GreaterThan(centavo) {
			l.Divergencias = append(l.Divergencias, DivPreco)
		}
		return l
	}
	vistos := map[string]bool{}
	for _, k := range append(append([]string{}, ordemPedido...), ordemNota...) {
		if vistos[k] {
			continue
		}
		vistos[k] = true
		l := linha(k)
		if len(l.Divergencias) > 0 {
			out.Divergencias++
		}
		out.Linhas = append(out.Linhas, l)
	}
	if out.TotalDivergente {
		out.Divergencias++
	}
	if out.Divergencias == 0 {
		out.Mensagem = "A nota bate com o pedido de compra."
	} else {
		out.Mensagem = "A nota difere do pedido de compra; confira as linhas marcadas. Dá para importar do mesmo jeito."
	}
	return out, nil
}

// conferenciaDaNota é a chamada única de LerXML: roda a conferência numa transação própria e nunca derruba a leitura do XML
// quando a busca automática falha; só um pedido escolhido à mão (pedidoID) devolve o erro.
func (s *Service) conferenciaDaNota(ctx context.Context, x CompraXML, pedidoID *uuid.UUID) (*ConferenciaNota, error) {
	// a conferência mostra quantidades e preços do pedido: só quem pode ver compras (importar sozinho não basta); o pedido escolhido à mão recusa
	if !perms.Has(ctx, "estoque.compras.ver") {
		if pedidoID != nil {
			return nil, perms.Require(ctx, "estoque.compras.ver")
		}
		return nil, nil
	}
	var c *ConferenciaNota
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { c, err = conferirNota(ctx, tx, x, pedidoID); return })
	if err != nil && pedidoID == nil {
		return nil, nil
	}
	return c, err
}

// ConferirXML lê o XML da NF-e de entrada e devolve só a conferência com o pedido de compra (leitura; não grava).
func (s *Service) ConferirXML(ctx context.Context, conteudo []byte, pedidoID *uuid.UUID) (*ConferenciaNota, error) {
	if err := perms.Require(ctx, "estoque.compras.ver"); err != nil {
		return nil, err
	}
	x, err := s.lerXMLSemPermissao(ctx, conteudo) // a leitura só informa: basta ver compras (importar é da tela de importação)
	if err != nil {
		return nil, err
	}
	if x.Conferencia, err = s.conferenciaDaNota(ctx, x, pedidoID); err != nil {
		return nil, err
	}
	if x.Conferencia == nil {
		return &ConferenciaNota{Politica: PoliticaNotaPedida, Linhas: []LinhaConferenciaNota{}, Candidatos: []PedidoCandidatoNota{}, Mensagem: "Não foi possível conferir a nota com um pedido agora."}, nil
	}
	return x.Conferencia, nil
}

// pedidoIDOpcional lê o id do pedido de compra informado (vazio = nenhum).
func pedidoIDOpcional(s string) (*uuid.UUID, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	id, err := uuid.Parse(strings.TrimSpace(s))
	if err != nil {
		return nil, apperr.InvalidMsg("Pedido de compra inválido.")
	}
	return &id, nil
}

// PedidoIDOpcional é o mesmo parse para o MCP.
func PedidoIDOpcional(s string) (*uuid.UUID, error) { return pedidoIDOpcional(s) }

// registrarConferencia grava, na compra recém-criada, o pedido a que a nota foi conferida e o resultado da conferência (COM-03).
// O pedido precisa ser da empresa (RLS), de produtos e do mesmo fornecedor; o resultado é refeito aqui a partir do XML autenticado
// (nunca aceito do cliente) e uma falha ao refazê-lo não impede a compra: fica só o vínculo.
func (s *Service) registrarConferencia(ctx context.Context, tx pgx.Tx, compraID, pedidoID uuid.UUID, xmlOrigem string) error {
	if xmlOrigem == "" {
		return nil // compra manual (sem XML autenticado): não guarda vínculo sem auditoria
	}
	var forn, loja uuid.UUID
	var tipo string
	if err := tx.QueryRow(ctx, `SELECT c.fornecedor_id, c.tipo, c.loja_id FROM compras c WHERE c.id = $1`, compraID).Scan(&forn, &tipo, &loja); err != nil {
		return err
	}
	var pForn, pLoja uuid.UUID
	var pTipo string
	switch err := tx.QueryRow(ctx, `SELECT fornecedor_id, tipo, loja_id FROM compras WHERE id = $1 AND deleted_at IS NULL`, pedidoID).Scan(&pForn, &pTipo, &pLoja); {
	case err == pgx.ErrNoRows:
		return apperr.NotFound("Pedido de compra")
	case err != nil:
		return err
	}
	if pTipo != "produto" || tipo != "produto" || pForn != forn || pLoja != loja || pedidoID == compraID {
		return apperr.InvalidMsg("O pedido de compra informado não é deste fornecedor.")
	}
	var conf []byte
	// erro de negócio (apperr) só deixa a compra sem o resultado; qualquer outro devolve, porque a transação pode ter abortado
	x, err := s.lerXML(ctx, []byte(xmlOrigem))
	if _, ok := apperr.As(err); err != nil && !ok {
		return err
	}
	if err == nil {
		c, err := conferirNota(ctx, tx, x, &pedidoID)
		if _, ok := apperr.As(err); err != nil && !ok {
			return err
		}
		if err == nil && c != nil {
			conf, _ = json.Marshal(c)
		}
	}
	_, err = tx.Exec(ctx, `UPDATE compras SET pedido_origem_id = $2, conferencia = $3 WHERE id = $1`, compraID, pedidoID, conf)
	return err
}
