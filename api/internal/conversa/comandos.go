package conversa

import (
	"cmp"
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/condicoes"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/vendas"
)

// toqueRes é o toque já traduzido: o comando e os ids que vieram no cartão (conferidos adiante, no banco, sob a empresa da sessão).
type toqueRes struct {
	cmd        Comando
	itemID     *uuid.UUID
	embalagem  *uuid.UUID
	clienteID  *uuid.UUID
	condicaoID *uuid.UUID
	opcaoID    string
	linha      *int
	quantidade string
	semCond    bool
}

type execucao struct {
	s      *Service
	v      *vivo
	r      *resultado
	codigo string
	in     ComandoInput
	toque  toqueRes
	viaIA  bool
}

func (e *execucao) deToque(_ context.Context, t Toque) (toqueRes, error) {
	r := toqueRes{itemID: t.ItemID, embalagem: t.EmbalagemID, clienteID: t.ClienteID, condicaoID: t.CondicaoID, opcaoID: t.OpcaoID, linha: t.Linha, quantidade: strings.TrimSpace(t.Quantidade)}
	falta := func(c string) error { return apperr.Invalid(map[string]string{c: "Falta o " + c + " do toque."}) }
	switch t.Tipo {
	case "adicionar":
		if t.ItemID == nil {
			return r, falta("item_id")
		}
		q := r.quantidade
		if q == "" {
			q = "1"
		}
		r.cmd = Comando{Acao: AcaoAdicionar, Quantidade: q}
	case "escolher":
		if t.OpcaoID == "" {
			return r, falta("opcao_id")
		}
		r.cmd = Comando{Acao: AcaoEscolher}
	case "cliente":
		if t.ClienteID == nil {
			return r, falta("cliente_id")
		}
		r.cmd = Comando{Acao: AcaoCliente}
	case "condicao":
		r.semCond = t.CondicaoID == nil
		r.cmd = Comando{Acao: AcaoCondicao, AVista: t.CondicaoID == nil}
	case "remover":
		if t.Linha == nil {
			return r, falta("linha")
		}
		r.cmd = Comando{Acao: AcaoRemover}
	case "quantidade":
		if t.Linha == nil || r.quantidade == "" {
			return r, falta("linha e quantidade")
		}
		r.cmd = Comando{Acao: AcaoQuantidade, Quantidade: r.quantidade}
	case "desfazer":
		r.cmd = Comando{Acao: AcaoDesfazer}
	case "confirmar":
		r.cmd = Comando{Acao: AcaoConfirmar}
	case "cancelar":
		r.cmd = Comando{Acao: AcaoCancelar}
	default:
		return r, apperr.InvalidMsg("Toque desconhecido.")
	}
	return r, nil
}

func (e *execucao) rodar(ctx context.Context, c Comando) error {
	if e.v.Estado != "aberto" {
		return apperr.Conflict("Este pedido já foi encerrado.")
	}
	if e.viaIA && (c.Acao == AcaoConfirmar || c.Acao == AcaoCancelar || c.Acao == AcaoEscolher || c.Acao == AcaoDesfazer) {
		return apperr.Forbidden("Confirmar, cancelar e escolher só valem por toque ou pela sua própria fala, nunca por interpretação da IA.")
	}
	// qualquer comando que não seja a resposta da pergunta aberta a descarta (a confirmação vale só logo depois do resumo)
	if c.Acao != AcaoEscolher && c.Acao != AcaoConfirmar && e.v.Pendente != nil {
		e.v.Pendente = nil
	}
	switch c.Acao {
	case AcaoAdicionar:
		return e.adicionar(ctx, c)
	case AcaoRemoverUltimo:
		return e.removerUltimo(ctx)
	case AcaoRemover:
		return e.remover(ctx, c)
	case AcaoQuantidade:
		return e.quantidade(ctx)
	case AcaoDesfazer:
		m, err := e.s.desfazer(ctx, e.v)
		if err != nil {
			return err
		}
		e.r.dizer(m)
		return e.mostrarCarrinho(ctx)
	case AcaoConfirmar:
		return e.confirmar(ctx)
	case AcaoCancelar:
		return e.cancelar(ctx)
	case AcaoCliente:
		return e.cliente(ctx, c)
	case AcaoCondicao:
		return e.condicao(ctx, c)
	case AcaoDesconto:
		return e.desconto(ctx, c)
	case AcaoRepetir:
		return e.repetir(ctx, c)
	case AcaoCostuma, AcaoDevendo:
		return e.consultaCliente(ctx, c)
	case AcaoEstoque, AcaoMostrar:
		return e.mostrar(ctx, c)
	case AcaoEscolher:
		return e.escolher(ctx, c)
	case AcaoResumo:
		return e.resumo(ctx)
	}
	return apperr.InvalidMsg("Comando desconhecido.")
}

// ---------- produtos ----------

func (s *Service) buscarItens(ctx context.Context, v *vivo, termo string, max int) ([]itens.ItemResumo, error) {
	lista, _, err := s.itens.Listar(ctx, itens.Produto, itens.Filtro{Q: termo, Page: 1, PerPage: max, Ativo: "true", LojaID: v.LojaID.String()})
	return lista, err
}

func (s *Service) itensPorID(ctx context.Context, v *vivo, ids []uuid.UUID) (map[uuid.UUID]itens.ItemResumo, error) {
	lista, _, err := s.itens.Listar(ctx, itens.Produto, itens.Filtro{IDs: ids, Page: 1, PerPage: len(ids) + 1, LojaID: v.LojaID.String()})
	out := map[uuid.UUID]itens.ItemResumo{}
	for _, it := range lista {
		out[it.ID] = it
	}
	return out, err
}

// unico escolhe o produto quando o termo não deixa dúvida: um resultado só que tem as palavras escritas (busca.Literal), código ou
// código de barras igual, ou nome igual. Um resultado só achado pelo som ou por erro de digitação é perguntado.
func unico(lista []itens.ItemResumo, termo string) *itens.ItemResumo {
	if len(lista) == 1 && busca.Literal(termo, lista[0].Nome, lista[0].Codigo, lista[0].CodigoBarras) {
		return &lista[0]
	}
	t := normaliza(termo)
	var achado *itens.ItemResumo
	n := 0
	for i := range lista {
		if normaliza(lista[i].Codigo) == t || (lista[i].CodigoBarras != "" && normaliza(lista[i].CodigoBarras) == t) {
			achado = &lista[i]
			n++
		}
	}
	if n == 1 {
		return achado
	}
	achado, n = nil, 0
	for i := range lista {
		if normaliza(lista[i].Nome) == t {
			achado = &lista[i]
			n++
		}
	}
	if n == 1 {
		return achado
	}
	return nil
}

// precoUnitarioDoChat é o preço por unidade do item (apelido `i`) que o chat mostra: produto não tem preço de venda no cadastro (só
// serviço); sem ele, o da tabela padrão; na loja com preço próprio, o dela.
func precoUnitarioDoChat(ctx context.Context, tx pgx.Tx, args []any) (string, []any, error) {
	propria, err := itens.TabelaPropriaTx(ctx, tx, authctx.Atual(ctx).LojaID)
	if err != nil {
		return "", nil, err
	}
	sql, args := itens.PrecoNaLojaSQL(propria, "i.id", `coalesce(i.valor_venda, (SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id WHERE p.item_id = i.id AND t.padrao AND t.ativo), 0)`, args)
	return sql, args, nil
}

func (s *Service) embalagensDe(ctx context.Context, ids []uuid.UUID) map[uuid.UUID][]CartaoEmbalagem {
	out := map[uuid.UUID][]CartaoEmbalagem{}
	if len(ids) == 0 {
		return out
	}
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		unitario, args, err := precoUnitarioDoChat(ctx, tx, []any{ids})
		if err != nil {
			return err
		}
		// x:ok sql: unitario é literal mais o $n de db.Condicoes (itens.PrecoNaLojaSQL)
		rows, err := tx.Query(ctx, `SELECT e.item_id, e.id, e.nome, e.sigla, e.fator::text, coalesce(e.preco_venda::text, ''), (`+unitario+`)::text
			FROM item_embalagens e JOIN itens i ON i.id = e.item_id WHERE e.item_id = ANY($1) AND e.uso IN ('venda', 'ambos') ORDER BY e.fator, e.nome`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item uuid.UUID
			var e CartaoEmbalagem
			var base string
			if err := rows.Scan(&item, &e.ID, &e.Nome, &e.Sigla, &e.Fator, &e.Preco, &base); err != nil {
				return err
			}
			if e.Preco == "" {
				e.Preco = num.DecOuZero(base).Mul(num.DecOuZero(e.Fator)).StringFixed(2)
			}
			e.Preco = brl(e.Preco)
			e.Fator = br.Quantidade(e.Fator)
			out[item] = append(out[item], e)
		}
		return rows.Err()
	})
	return out
}

func (s *Service) produtoCartao(ctx context.Context, lista []itens.ItemResumo) []CartaoProduto {
	ids := make([]uuid.UUID, len(lista))
	for i, it := range lista {
		ids[i] = it.ID
	}
	embs := s.embalagensDe(ctx, ids)
	out := make([]CartaoProduto, 0, len(lista))
	for _, it := range lista {
		p := CartaoProduto{ItemID: it.ID, Nome: it.Nome, Codigo: it.Codigo, Preco: brl(it.ValorVenda), FotoID: it.FotoID, Embalagens: embs[it.ID]}
		if p.Embalagens == nil {
			p.Embalagens = []CartaoEmbalagem{}
		}
		est := num.DecOuZero(it.Estoque)
		p.Estoque = br.Quantidade(it.Estoque) + " " + it.UnidadeSigla
		p.SemEstoque = !est.IsPositive()
		out = append(out, p)
	}
	return out
}

func opcoesDe(lista []itens.ItemResumo) []CartaoOpcao {
	out := make([]CartaoOpcao, 0, len(lista))
	for _, it := range lista {
		out = append(out, CartaoOpcao{ID: it.ID.String(), Rotulo: it.Nome, Detalhe: brl(it.ValorVenda) + " · cód. " + it.Codigo})
	}
	return out
}

func (e *execucao) perguntar(tipo, titulo, pergunta string, ops []CartaoOpcao, extra pendente) {
	extra.Tipo = tipo
	extra.Opcoes = make([]string, len(ops))
	for i, o := range ops {
		extra.Opcoes[i] = o.ID
	}
	e.v.Pendente = &extra
	e.r.cartao(Cartao{Tipo: TipoEscolha, Titulo: titulo, Texto: pergunta, Opcoes: ops})
	e.r.dizer(pergunta)
}

func (e *execucao) adicionar(ctx context.Context, c Comando) error {
	q := num.DecOuZero(c.Quantidade)
	if c.Quantidade == "" {
		q = decimal.NewFromInt(1)
	}
	if !q.IsPositive() || q.GreaterThan(decimal.NewFromInt(100000)) {
		return apperr.InvalidMsg("A quantidade precisa ser maior que zero.")
	}
	if e.toque.itemID != nil {
		return e.adicionarEscolhido(ctx, *e.toque.itemID, q.String(), c.Unidade, e.toque.embalagem)
	}
	lista, err := e.s.buscarItens(ctx, e.v, c.Termo, 6)
	if err != nil {
		return err
	}
	if len(lista) == 0 {
		if e.in.UsarIA && !e.viaIA && !e.r.usouIA {
			return errTentarIA
		}
		e.r.dizer("Nenhum produto encontrado com «" + c.Termo + "». Diga outro nome ou o código.")
		return nil
	}
	if it := unico(lista, c.Termo); it != nil {
		return e.adicionarEscolhido(ctx, it.ID, q.String(), c.Unidade, nil)
	}
	pergunta := "Há " + strconv.Itoa(len(lista)) + " produtos para «" + c.Termo + "». Qual deles?"
	titulo := "Qual deles?"
	if len(lista) == 1 {
		titulo, pergunta = "Produto parecido", "Há um produto semelhante a «"+c.Termo+"». É este?"
	}
	e.perguntar("adicionar", titulo, pergunta, opcoesDe(lista), pendente{Quantidade: q.String(), Unidade: c.Unidade})
	return nil
}

// errTentarIA volta ao chamador para ele pedir à IA que traduza a frase.
var errTentarIA = apperr.InvalidMsg("tentar IA")

type itemBasico struct {
	ID              uuid.UUID
	Nome            string
	PossuiVariacoes bool
	PaiID           *uuid.UUID
}

func (s *Service) itemBasico(ctx context.Context, id uuid.UUID) (itemBasico, error) {
	var b itemBasico
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id, nome, possui_variacoes, pai_id FROM itens WHERE id = $1 AND deleted_at IS NULL AND ativo AND tipo IN ('produto', 'servico')`, id).
			Scan(&b.ID, &b.Nome, &b.PossuiVariacoes, &b.PaiID)
	})
	if err == pgx.ErrNoRows {
		return b, apperr.NotFound("Produto")
	}
	return b, err
}

// opcoesVariacao lista as variações ativas de um produto (até 12), como opções de escolha. Serve à pergunta «qual variação?» e à leitura
// de arquivo (CRM-G07), que mostra as mesmas opções.
func (s *Service) opcoesVariacao(ctx context.Context, b itemBasico) ([]CartaoOpcao, error) {
	var ops []CartaoOpcao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		preco, args, err := precoUnitarioDoChat(ctx, tx, []any{b.ID})
		if err != nil {
			return err
		}
		// x:ok sql: preco é literal mais o $n de db.Condicoes (itens.PrecoNaLojaSQL)
		rows, err := tx.Query(ctx, `SELECT i.id, coalesce(nullif(i.variacao, ''), i.nome), (`+preco+`)::text FROM itens i WHERE i.pai_id = $1 AND i.deleted_at IS NULL AND i.ativo ORDER BY i.variacao, i.nome LIMIT 12`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var vid uuid.UUID
			var nome, preco string
			if err := rows.Scan(&vid, &nome, &preco); err != nil {
				return err
			}
			ops = append(ops, CartaoOpcao{ID: vid.String(), Rotulo: b.Nome + " · " + nome, Detalhe: brl(preco)})
		}
		return rows.Err()
	})
	return ops, err
}

func (e *execucao) adicionarEscolhido(ctx context.Context, id uuid.UUID, quantidade, unidade string, embID *uuid.UUID) error {
	b, err := e.s.itemBasico(ctx, id)
	if err != nil {
		return err
	}
	if b.PossuiVariacoes {
		ops, err := e.s.opcoesVariacao(ctx, b)
		if err != nil {
			return err
		}
		if len(ops) == 0 {
			return apperr.Conflict(b.Nome + " tem variações, mas nenhuma está ativa.")
		}
		e.perguntar("adicionar", "Qual variação?", b.Nome+" tem variações. Qual delas?", ops, pendente{Quantidade: quantidade, Unidade: unidade})
		return nil
	}
	// embalagem: a pessoa disse «caixa» ou tocou numa embalagem
	var emb *CartaoEmbalagem
	nota := ""
	embs := e.s.embalagensDe(ctx, []uuid.UUID{id})[id]
	if embID != nil {
		for i := range embs {
			if embs[i].ID == *embID {
				emb = &embs[i]
			}
		}
		if emb == nil {
			return apperr.Invalid(map[string]string{"embalagem_id": "Esta embalagem não é do produto."})
		}
	} else if unidade != "" && unidade != "un" {
		emb = embalagemPorFala(embs, unidade)
		if emb == nil && unidade != "kg" && unidade != "l" && unidade != "m" {
			nota = " (embalagem «" + unidade + "» não encontrada neste produto: foi usada a unidade)"
		}
	}
	mensagem := ""
	criado, err := e.s.aplicar(ctx, e.v, e.codigo, func(in *vendas.PedidoInput) error {
		var embUUID *uuid.UUID
		if emb != nil {
			embUUID = &emb.ID
		}
		for i := range in.Itens {
			l := &in.Itens[i]
			if l.ItemID == id && num.IgualPtr(l.EmbalagemID, embUUID) && caixaDeHoje(*l, emb) {
				l.Quantidade = num.DecOuZero(l.Quantidade).Add(num.DecOuZero(quantidade)).String()
				return nil
			}
		}
		in.Itens = append(in.Itens, vendas.PedidoItemInput{ItemID: id, Quantidade: num.DecOuZero(quantidade).String(), EmbalagemID: embUUID})
		return nil
	})
	if err != nil {
		return err
	}
	unid := ""
	if emb != nil {
		unid = " " + emb.Sigla
	}
	mensagem = "Adicionei " + br.Quantidade(quantidade) + unid + " de " + b.Nome + "." + nota
	if criado == nil && e.v.PedidoID == nil {
		mensagem = "Anotei " + br.Quantidade(quantidade) + unid + " de " + b.Nome + "." + nota + " Diga o cliente (ex.: «cliente Maria») para criar o orçamento."
	}
	mensagem += e.s.avisoEstoque(ctx, e.v, id, quantidade, emb)
	e.r.dizer(mensagem)
	e.v.Pendente = nil
	return e.mostrarCarrinho(ctx)
}

// avisoEstoque devolve « Atenção: há só X em estoque nesta loja.» quando o saldo não cobre a quantidade (embalagem × fator); vazio se cobre.
// É só um aviso: quem decide o que fazer com o estoque curto é a regra de vendas ao gravar o pedido.
func (s *Service) avisoEstoque(ctx context.Context, v *vivo, id uuid.UUID, quantidade string, emb *CartaoEmbalagem) string {
	info, err := s.itensPorID(ctx, v, []uuid.UUID{id})
	if err != nil {
		return ""
	}
	it, ok := info[id]
	if !ok {
		return ""
	}
	f := decimal.NewFromInt(1)
	if emb != nil {
		f = num.DecOuZero(strings.ReplaceAll(emb.Fator, ",", "."))
	}
	if num.DecOuZero(it.Estoque).LessThan(num.DecOuZero(quantidade).Mul(f)) {
		return " Atenção: há apenas " + br.Quantidade(it.Estoque) + " " + it.UnidadeSigla + " em estoque nesta loja."
	}
	return ""
}

var falaParaNome = map[string]string{"cx": "caixa", "fd": "fardo", "pct": "pacote", "un": "unidade", "kg": "kg", "m": "metro", "l": "litro", "par": "par", "sc": "saco", "pc": "peca", "disp": "display", "bdj": "bandeja", "rl": "rolo"}

// caixaDeHoje: somar na linha que já está só quando ela é da mesma caixa que se vende hoje (fator-61b); a linha salva em outra
// caixa fica como está e o pedido novo entra em linha própria. emb nil = unidade base.
func caixaDeHoje(l vendas.PedidoItemInput, emb *CartaoEmbalagem) bool {
	if l.Fator == "" {
		return true
	}
	return emb != nil && num.TextoOuZero(l.Fator).Equal(num.TextoOuZero(emb.Fator))
}

func embalagemPorFala(embs []CartaoEmbalagem, un string) *CartaoEmbalagem {
	nome := falaParaNome[un]
	for i := range embs {
		if normaliza(embs[i].Sigla) == un || (nome != "" && strings.HasPrefix(normaliza(embs[i].Nome), nome)) {
			return &embs[i]
		}
	}
	return nil
}

func (e *execucao) mostrarCarrinho(ctx context.Context) error {
	est, _, err := e.s.montarEstado(ctx, e.v)
	if err != nil {
		return err
	}
	if len(est.Itens) == 0 {
		e.r.cartao(Cartao{Tipo: TipoCarrinho, Titulo: "Pedido vivo", Texto: "Nenhum item ainda.", Linhas: []CartaoLinha{}, Total: est.Total})
		return nil
	}
	e.r.cartao(Cartao{Tipo: TipoCarrinho, Titulo: "Pedido vivo", Linhas: est.Itens, Total: est.Total, Link: est.Link})
	return nil
}

func (e *execucao) removerUltimo(ctx context.Context) error {
	est, _, err := e.s.montarEstado(ctx, e.v)
	if err != nil {
		return err
	}
	if len(est.Itens) == 0 {
		e.r.dizer("O pedido ainda não tem itens.")
		return nil
	}
	return e.removerLinha(ctx, len(est.Itens)-1)
}

func (e *execucao) removerLinha(ctx context.Context, idx int) error {
	nome := ""
	_, err := e.s.aplicar(ctx, e.v, e.codigo, func(in *vendas.PedidoInput) error {
		if idx < 0 || idx >= len(in.Itens) {
			return apperr.Invalid(map[string]string{"linha": "Esta linha não existe mais no pedido."})
		}
		in.Itens = append(in.Itens[:idx:idx], in.Itens[idx+1:]...)
		return nil
	})
	if err != nil {
		return err
	}
	e.r.dizer("Tirei o item" + nome + ".")
	return e.mostrarCarrinho(ctx)
}

func (e *execucao) remover(ctx context.Context, c Comando) error {
	if e.toque.linha != nil {
		return e.removerLinha(ctx, *e.toque.linha)
	}
	est, _, err := e.s.montarEstado(ctx, e.v)
	if err != nil {
		return err
	}
	if len(est.Itens) == 0 {
		e.r.dizer("O pedido ainda não tem itens.")
		return nil
	}
	t := normaliza(c.Termo)
	var ops []CartaoOpcao
	for i, it := range est.Itens {
		if strings.Contains(normaliza(it.Nome), t) {
			ops = append(ops, CartaoOpcao{ID: strconv.Itoa(i), Rotulo: it.Nome, Detalhe: it.Quantidade + " " + it.Unidade})
		}
	}
	switch len(ops) {
	case 0:
		e.r.dizer("«" + c.Termo + "» não foi encontrado no pedido.")
		return nil
	case 1:
		i, _ := strconv.Atoi(ops[0].ID)
		return e.removerLinha(ctx, i)
	}
	e.perguntar("remover", "Qual remover?", "Há mais de um item parecido. Qual remover?", ops, pendente{})
	return nil
}

func (e *execucao) quantidade(ctx context.Context) error {
	q := num.DecOuZero(e.toque.quantidade)
	if !q.IsPositive() {
		return apperr.Invalid(map[string]string{"quantidade": "A quantidade precisa ser maior que zero."})
	}
	idx := *e.toque.linha
	_, err := e.s.aplicar(ctx, e.v, e.codigo, func(in *vendas.PedidoInput) error {
		if idx < 0 || idx >= len(in.Itens) {
			return apperr.Invalid(map[string]string{"linha": "Esta linha não existe mais no pedido."})
		}
		in.Itens[idx].Quantidade = q.String()
		return nil
	})
	if err != nil {
		return err
	}
	e.r.dizer("Quantidade ajustada.")
	return e.mostrarCarrinho(ctx)
}

// ---------- escolha entre chips ----------

func (e *execucao) escolher(ctx context.Context, c Comando) error {
	pd := e.v.Pendente
	if pd == nil || pd.Tipo == "confirmar" {
		e.r.dizer("Nenhuma escolha pendente.")
		return nil
	}
	id := ""
	if e.toque.opcaoID != "" {
		for _, o := range pd.Opcoes {
			if o == e.toque.opcaoID {
				id = o
			}
		}
		if id == "" {
			return apperr.NotFound("Opção")
		}
	} else if c.Opcao >= 1 && c.Opcao <= len(pd.Opcoes) {
		id = pd.Opcoes[c.Opcao-1]
	} else {
		e.r.dizer("Diga o número da opção, de 1 a " + strconv.Itoa(len(pd.Opcoes)) + ".")
		return nil
	}
	e.v.Pendente = nil
	switch pd.Tipo {
	case "adicionar":
		u, err := uuid.Parse(id)
		if err != nil {
			return apperr.NotFound("Produto")
		}
		return e.adicionarEscolhido(ctx, u, pd.Quantidade, pd.Unidade, nil)
	case "cliente":
		u, err := uuid.Parse(id)
		if err != nil {
			return apperr.NotFound("Cliente")
		}
		switch pd.Acao {
		case AcaoDevendo, AcaoCostuma:
			return e.responderCliente(ctx, pd.Acao, u)
		case AcaoRepetir:
			return e.repetirDe(ctx, u)
		}
		return e.definirCliente(ctx, u)
	case "condicao":
		u, err := uuid.Parse(id)
		if err != nil {
			return apperr.NotFound("Condição")
		}
		return e.definirCondicao(ctx, &u)
	case "remover":
		i, err := strconv.Atoi(id)
		if err != nil {
			return apperr.NotFound("Linha")
		}
		return e.removerLinha(ctx, i)
	}
	return nil
}

// ---------- cliente ----------

func (e *execucao) cliente(ctx context.Context, c Comando) error {
	if e.toque.clienteID != nil {
		return e.definirCliente(ctx, *e.toque.clienteID)
	}
	lista, _, err := e.s.cad.Listar(ctx, cadastros.Cliente, cadastros.Filtro{Q: c.Termo, Page: 1, PerPage: 6, Ativo: "true"})
	if err != nil {
		return err
	}
	if len(lista) == 0 {
		e.r.dizer("Nenhum cliente encontrado com «" + c.Termo + "».")
		return nil
	}
	if p := umCliente(lista, c.Termo); p != nil {
		return e.definirCliente(ctx, p.ID)
	}
	e.perguntarCliente(ctx, lista, c.Termo, "Há "+strconv.Itoa(len(lista))+" clientes para «"+c.Termo+"». Qual deles?", "")
	return nil
}

// umCliente é o mesmo critério do unico para cadastros: um só resultado que tem as palavras escritas, ou um nome idêntico. Um só
// achado pelo som ou por erro de digitação não é escolhido sozinho.
func umCliente(lista []cadastros.PessoaResumo, termo string) *cadastros.PessoaResumo {
	if len(lista) == 1 && literalPessoa(lista[0], termo) {
		return &lista[0]
	}
	t := normaliza(termo)
	for i := range lista {
		if normaliza(lista[i].Nome) == t {
			return &lista[i]
		}
	}
	return nil
}

func literalPessoa(p cadastros.PessoaResumo, termo string) bool {
	return busca.Literal(termo, p.Nome, p.RazaoSocial, strconv.FormatInt(p.Codigo, 10), p.Documento, p.DocumentoFormatado, p.Email, p.Telefone, p.Celular)
}

// perguntarCliente oferece os achados; `acao` é o que o toque faz depois (vazia: define o cliente do pedido).
func (e *execucao) perguntarCliente(ctx context.Context, lista []cadastros.PessoaResumo, termo, pergunta string, acao Acao) {
	titulo := "Qual cliente?"
	if len(lista) == 1 {
		titulo, pergunta = "Cliente parecido", "Há um cliente semelhante a «"+termo+"». É este?"
	}
	ops := make([]CartaoOpcao, len(lista))
	for i, p := range lista {
		ops[i] = CartaoOpcao{ID: p.ID.String(), Rotulo: p.Nome, Detalhe: strings.TrimSpace(acesso.Texto(ctx, acesso.ClassePessoal, "documento", p.DocumentoFormatado) + " " + p.Cidade)}
	}
	e.perguntar("cliente", titulo, pergunta, ops, pendente{Acao: acao})
}

func (e *execucao) definirCliente(ctx context.Context, id uuid.UUID) error {
	nome, err := e.s.nomeClienteValido(ctx, id)
	if err != nil {
		return err
	}
	if _, err := e.s.aplicar(ctx, e.v, e.codigo, func(in *vendas.PedidoInput) error {
		in.ClienteID = &id
		return nil
	}); err != nil {
		return err
	}
	e.v.ClienteID = &id
	e.r.dizer("Cliente: " + nome + ".")
	cc, err := e.s.clienteCartao(ctx, e.v, id)
	if err != nil {
		return err
	}
	e.r.cartao(Cartao{Tipo: TipoCliente, Titulo: "Cliente", Cliente: &cc})
	if e.v.PedidoID != nil {
		return e.mostrarCarrinho(ctx)
	}
	return nil
}

func (s *Service) nomeClienteValido(ctx context.Context, id uuid.UUID) (string, error) {
	var nome string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		//nome:ok só cliente ativo e não excluído (papel e ativo): não é a leitura por id de NomeDe
		return tx.QueryRow(ctx, `SELECT nome FROM pessoas WHERE id = $1 AND papel = 'cliente' AND deleted_at IS NULL AND ativo`, id).Scan(&nome)
	})
	if err == pgx.ErrNoRows {
		return "", apperr.NotFound("Cliente")
	}
	return nome, err
}

func (s *Service) clienteCartao(ctx context.Context, v *vivo, id uuid.UUID) (CartaoCliente, error) {
	pr := authctx.Atual(ctx)
	out := CartaoCliente{ID: id, CostumaLevar: []CartaoHabito{}}
	var disponivel, comprometido string
	var nasLojas bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var cidade *string
		if err := tx.QueryRow(ctx, `SELECT p.nome, coalesce(p.documento, ''), e.cidade
			FROM pessoas p `+endereco.Lateral("e", "p.id", endereco.Cidade)+` WHERE p.id = $1`, id).Scan(&out.Nome, &out.Documento, &cidade); err != nil {
			return err
		}
		if cidade != nil {
			out.Cidade = *cidade
		}
		out.Documento = br.FormatDoc(out.Documento)
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		var filtro any
		if restrito {
			filtro = lojas
		}
		if pr.Can("vendas.vendas.ver") || pr.Can("vendas.orcamentos.ver") {
			rows, err := tx.Query(ctx, `SELECT pi.item_id, i.nome, count(DISTINCT p.id) FROM pedido_itens pi JOIN pedidos p ON p.id = pi.pedido_id JOIN itens i ON i.id = pi.item_id
				WHERE p.cliente_id = $1 AND p.deleted_at IS NULL AND ($2::uuid[] IS NULL OR p.loja_id = ANY($2)) AND ($3::uuid IS NULL OR p.id <> $3)
				GROUP BY pi.item_id, i.nome ORDER BY count(DISTINCT p.id) DESC, max(p.created_at) DESC LIMIT 5`, id, filtro, v.PedidoID)
			if err != nil {
				return err
			}
			for rows.Next() {
				var h CartaoHabito
				if err := rows.Scan(&h.ItemID, &h.Nome, &h.Vezes); err != nil {
					rows.Close()
					return err
				}
				out.CostumaLevar = append(out.CostumaLevar, h)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			var etapa, data, total string
			var numero int64
			err = tx.QueryRow(ctx, `SELECT p.etapa, coalesce(p.numero_venda, p.numero_orcamento), to_char(coalesce(p.data_venda, p.data_orcamento), 'DD/MM/YYYY'), p.total::text FROM pedidos p
				WHERE p.cliente_id = $1 AND p.deleted_at IS NULL AND ($2::uuid[] IS NULL OR p.loja_id = ANY($2)) AND ($3::uuid IS NULL OR p.id <> $3)
				ORDER BY (p.etapa = 'venda') DESC, p.created_at DESC LIMIT 1`, id, filtro, v.PedidoID).Scan(&etapa, &numero, &data, &total)
			if err == nil {
				rot := "orçamento"
				if etapa == "venda" {
					rot = "venda"
				}
				out.UltimoPedido = rot + " " + strconv.FormatInt(numero, 10) + ", " + data + ", " + brl(total)
			} else if err != pgx.ErrNoRows {
				return err
			}
		}
		if pr.Can("cadastros.clientes.ver") {
			cr, err := cadastros.CreditoDoClienteVisto(ctx, tx, id, nil, lojas, restrito)
			if err != nil {
				return err
			}
			out.SaldoAberto = brl(cr.EmUso.String())
			out.Devendo = cr.EmUso.IsPositive()
			nasLojas = restrito
			if cr.Comprometido.IsPositive() {
				comprometido = brl(cr.Comprometido.String())
			}
			if cr.Limite != nil {
				out.Limite = brl(cr.Limite.String())
				total, _, err := cadastros.CreditoDoLimiteVisto(ctx, tx, id, nil, lojas, restrito) // REGRAS-78: o disponível é o da empresa
				if err != nil {
					return err
				}
				disponivel = brl(decimal.Max(decimal.Zero, cr.Limite.Sub(total.EmUso).Sub(total.Comprometido)).String())
				if cr.Rede != nil {
					out.Limite += " (rede)"
				}
			}
		}
		return nil
	})
	out = acesso.Moldar(ctx, out) // PERM-17: o cartão vai guardado na conversa e a resposta em texto lê daqui
	if out.SaldoAberto != "" {
		out.comprometido, out.nasLojas = comprometido, nasLojas
	}
	if out.Limite != "" {
		out.disponivel = disponivel
	}
	return out, err
}

func lojasOuNil(l []uuid.UUID, restrito bool) []uuid.UUID {
	if restrito {
		return l
	}
	return nil
}

func (e *execucao) clienteAlvo(ctx context.Context, termo string, acao Acao) (*uuid.UUID, error) {
	if termo == "" {
		if _, err := e.s.obterPedido(ctx, e.v); err != nil { // o cliente que o orçamento tem agora, não o anotado antes
			return nil, err
		}
		if e.v.ClienteID == nil {
			e.r.dizer("De qual cliente? Diga «cliente» e o nome.")
		}
		return e.v.ClienteID, nil
	}
	lista, _, err := e.s.cad.Listar(ctx, cadastros.Cliente, cadastros.Filtro{Q: termo, Page: 1, PerPage: 6, Ativo: "true"})
	if err != nil {
		return nil, err
	}
	switch {
	case len(lista) == 0:
		e.r.dizer("Nenhum cliente encontrado com «" + termo + "».")
		return nil, nil
	}
	if p := umCliente(lista, termo); p != nil {
		return &p.ID, nil
	}
	e.perguntarCliente(ctx, lista, termo, "Há mais de um cliente para «"+termo+"». Qual deles?", acao)
	return nil, nil
}

func (e *execucao) consultaCliente(ctx context.Context, c Comando) error {
	id, err := e.clienteAlvo(ctx, c.Termo, c.Acao)
	if err != nil || id == nil {
		return err
	}
	return e.responderCliente(ctx, c.Acao, *id)
}

// responderCliente diz quanto o cliente deve ou o que costuma levar, sem mexer no pedido.
func (e *execucao) responderCliente(ctx context.Context, acao Acao, id uuid.UUID) error {
	cc, err := e.s.clienteCartao(ctx, e.v, id)
	if err != nil {
		return err
	}
	switch acao {
	case AcaoDevendo:
		if cc.SaldoAberto == "" {
			e.r.dizer("Você não tem permissão para ver o financeiro do cliente.")
		} else {
			// quem não vê todas as lojas recebe a conta das lojas dele, e a frase diz isso: a venda confere o total da empresa
			onde := ""
			if cc.nasLojas {
				onde = " nas suas lojas"
			}
			if cc.Devendo {
				e.r.dizer(cc.Nome + " tem saldo devedor de " + cc.SaldoAberto + " em aberto" + onde + ".")
			} else {
				e.r.dizer(cc.Nome + " não tem valores em aberto" + onde + ".")
			}
			if cc.comprometido != "" {
				e.r.dizer("Há " + cc.comprometido + " em vendas aprovadas ainda sem financeiro" + onde + ".")
			}
			if cc.disponivel != "" {
				e.r.dizer("Limite de crédito: " + cc.Limite + ". Crédito disponível: " + cc.disponivel + ".")
			}
		}
	default:
		if len(cc.CostumaLevar) == 0 {
			e.r.dizer(cc.Nome + " ainda não tem pedidos para indicar compras recorrentes.")
		} else {
			e.r.dizer("Compras recorrentes de " + cc.Nome + ":")
		}
	}
	e.r.cartao(Cartao{Tipo: TipoCliente, Titulo: "Cliente", Cliente: &cc})
	return nil
}

// ---------- condição, desconto ----------

func (e *execucao) condicao(ctx context.Context, c Comando) error {
	if e.toque.condicaoID != nil {
		return e.definirCondicao(ctx, e.toque.condicaoID)
	}
	if c.AVista {
		return e.definirCondicao(ctx, nil)
	}
	lista, err := e.s.cond.Listar(ctx, "", true)
	if err != nil {
		return err
	}
	var achadas []condicoes.CondicaoPagamento
	for _, cp := range lista {
		switch {
		case len(c.Parcelas) == 1 && c.Parcelas[0] < 0:
			if len(cp.Parcelas) == -c.Parcelas[0] {
				achadas = append(achadas, cp)
			}
		case len(c.Parcelas) > 0:
			if len(cp.Parcelas) == len(c.Parcelas) {
				ok := true
				for i := range cp.Parcelas {
					if cp.Parcelas[i].Dias != c.Parcelas[i] {
						ok = false
					}
				}
				if ok {
					achadas = append(achadas, cp)
				}
			}
		default:
			if strings.Contains(normaliza(cp.Nome), normaliza(c.Termo)) {
				achadas = append(achadas, cp)
			}
		}
	}
	switch len(achadas) {
	case 0:
		e.r.dizer("Nenhuma condição de pagamento encontrada com «" + c.Termo + "». Diga «à vista» ou o nome de uma condição cadastrada.")
		return nil
	case 1:
		id := achadas[0].ID
		return e.definirCondicao(ctx, &id)
	}
	ops := make([]CartaoOpcao, len(achadas))
	for i, cp := range achadas {
		ops[i] = CartaoOpcao{ID: cp.ID.String(), Rotulo: cp.Nome, Detalhe: texto.Plural(len(cp.Parcelas), "parcela", "parcelas")}
	}
	e.perguntar("condicao", "Qual condição?", "Há mais de uma condição parecida. Qual?", ops, pendente{})
	return nil
}

func (e *execucao) definirCondicao(ctx context.Context, id *uuid.UUID) error {
	nome := "À vista"
	cond := "avista"
	if id != nil {
		cp, err := e.s.cond.Obter(ctx, *id)
		if err != nil {
			return err
		}
		if !cp.Ativa {
			return apperr.Conflict("Esta condição de pagamento está inativa.")
		}
		nome = cp.Nome
		if len(cp.Parcelas) > 1 {
			cond = "parcelado"
		}
	}
	if _, err := e.s.aplicar(ctx, e.v, e.codigo, func(in *vendas.PedidoInput) error {
		in.CondicaoPagamentoID, in.Condicao, in.Parcelas = id, cond, nil
		return nil
	}); err != nil {
		return err
	}
	e.v.CondicaoID = id
	e.r.dizer("Condição: " + nome + ".")
	return e.cartaoCondicoes(ctx, nome, "", false)
}

func (e *execucao) cartaoCondicoes(ctx context.Context, atual, alcada string, pedirCodigo bool) error {
	cc := CartaoCondicoes{Atual: atual, Parcelas: []CartaoParcela{}, AvisoAlcada: alcada, PedirCodigoGerente: pedirCodigo}
	if p, err := e.s.obterPedido(ctx, e.v); err == nil && p != nil {
		for _, pc := range p.Parcelas {
			cc.Parcelas = append(cc.Parcelas, CartaoParcela{Numero: pc.Numero, Vencimento: br.DataBR(pc.Vencimento), Valor: brl(pc.Valor)})
		}
		if num.DecOuZero(p.Desconto).IsPositive() {
			cc.Desconto = br.Quantidade(p.Desconto) + "%"
			if p.DescontoTipo != "percentual" {
				cc.Desconto = brl(p.Desconto)
			}
		}
	}
	e.r.cartao(Cartao{Tipo: TipoCondicoes, Titulo: "Condições", Condicoes: &cc})
	if e.v.PedidoID != nil {
		return e.mostrarCarrinho(ctx)
	}
	return nil
}

func (e *execucao) desconto(ctx context.Context, c Comando) error {
	pct := num.DecOuZero(c.Percentual)
	if !pct.IsPositive() || pct.GreaterThan(decimal.NewFromInt(100)) {
		return apperr.InvalidMsg("O desconto precisa ficar entre 0 e 100%.")
	}
	if e.v.PedidoID == nil {
		e.r.dizer("Adicione os itens antes do desconto.")
		return nil
	}
	_, err := e.s.aplicar(ctx, e.v, e.codigo, func(in *vendas.PedidoInput) error {
		in.Desconto, in.DescontoTipo = pct.String(), "percentual"
		return nil
	})
	if err != nil {
		if a, ok := apperr.As(err); ok && a.Kind == apperr.KindInvalid {
			msg := a.Fields["desconto"]
			if msg == "" {
				msg = a.Fields["codigo_gerente"]
			}
			if msg != "" {
				// a alçada do vendedor: o fluxo que já existe (código de gerente) segue valendo
				e.r.dizer(msg)
				return e.cartaoCondicoes(ctx, e.nomeCondicao(ctx), msg, true)
			}
		}
		return err
	}
	e.r.dizer("Desconto de " + br.Quantidade(pct.String()) + "% aplicado.")
	return e.cartaoCondicoes(ctx, e.nomeCondicao(ctx), "", false)
}

func (e *execucao) nomeCondicao(ctx context.Context) string {
	est, _, _ := e.s.montarEstado(ctx, e.v)
	return est.Condicao
}

// ---------- repetir o último pedido ----------

func (e *execucao) repetir(ctx context.Context, c Comando) error {
	id, err := e.clienteAlvo(ctx, c.Termo, AcaoRepetir)
	if err != nil || id == nil {
		return err
	}
	return e.repetirDe(ctx, *id)
}

// repetirDe leva ao pedido o último pedido do cliente, com os preços de hoje.
func (e *execucao) repetirDe(ctx context.Context, id uuid.UUID) error {
	var origem uuid.UUID
	var etapa string
	var achou, pulou bool
	err := e.s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		var filtro any
		if restrito {
			filtro = lojas
		}
		achou, err = db.Opcional(tx.QueryRow(ctx, `SELECT id, etapa FROM pedidos p WHERE cliente_id = $1 AND deleted_at IS NULL AND ($2::uuid[] IS NULL OR loja_id = ANY($2)) AND ($3::uuid IS NULL OR id <> $3)
			AND `+vendas.PedidoNaoCanceladoSQL("p")+`
			ORDER BY (etapa = 'venda') DESC, created_at DESC LIMIT 1`, id, filtro, e.v.PedidoID), &origem, &etapa)
		if err != nil || !achou {
			return err
		}
		// há um mais novo que ficou para trás (cancelado ou de outra loja)? então a resposta diz a data do que foi repetido
		return tx.QueryRow(ctx, `SELECT id <> $3 FROM pedidos WHERE cliente_id = $1 AND deleted_at IS NULL AND ($2::uuid IS NULL OR id <> $2)
			ORDER BY (etapa = 'venda') DESC, created_at DESC LIMIT 1`, id, e.v.PedidoID, origem).Scan(&pulou)
	})
	if err != nil {
		return err
	}
	if !achou {
		e.r.dizer("Este cliente ainda não tem pedido para repetir.")
		return nil
	}
	ant, err := e.s.vendas.Obter(ctx, etapa, origem)
	if err != nil {
		return err
	}
	if _, err := e.s.nomeClienteValido(ctx, id); err != nil {
		return err
	}
	// a regra do que pode ser repetido e de qual tabela vale é a mesma do botão do Modo vendedor (vendas.LinhasParaRepetir)
	var linhas []vendas.LinhaRepetir
	if err := e.s.db.Tx(ctx, func(tx pgx.Tx) error {
		m, err := vendas.LinhasParaRepetir(ctx, tx, []uuid.UUID{origem})
		linhas = m[origem]
		return err
	}); err != nil {
		return err
	}
	// uma linha do motor para cada linha do pedido, na mesma ordem
	if len(linhas) != len(ant.Itens) {
		return apperr.Conflict("O pedido foi alterado durante a leitura. Solicite novamente.")
	}
	fora, porUnidade, visto := []string{}, []string{}, map[uuid.UUID]bool{}
	repetidos := 0
	for _, l := range linhas {
		if l.NaoAceita { // a opcional que o cliente não aceitou não foi comprada
			continue
		}
		if l.Fora == "" {
			repetidos++
		} else if !visto[l.ItemID] {
			visto[l.ItemID] = true
			fora = append(fora, l.Nome+" ("+l.Motivo+")")
		}
	}
	qual := "último pedido"
	data := cmp.Or(ant.DataVenda, ant.DataOrcamento)
	if d := br.DataBR(data); pulou && d != data { // igual à entrada = não é uma data
		qual = "pedido de " + d[:5] // dd/mm
	}
	if repetidos == 0 {
		if len(fora) == 0 {
			e.r.dizer("O " + qual + " só tem opcionais que o cliente não aceitou.")
		} else {
			e.r.dizer("Nada do " + qual + " pode ser vendido hoje: " + strings.Join(fora, ", ") + ".")
		}
		return nil
	}
	ids := make([]uuid.UUID, len(ant.Itens))
	for i, it := range ant.Itens {
		ids[i] = it.ItemID
	}
	caixasHoje := e.s.embalagensDe(ctx, ids)
	if _, err := e.s.aplicar(ctx, e.v, e.codigo, func(in *vendas.PedidoInput) error {
		in.ClienteID = &id
		porUnidade = porUnidade[:0]
		for n, it := range ant.Itens {
			l := linhas[n]
			if l.Fora != "" || l.NaoAceita {
				continue
			}
			novo := vendas.ItemInputDe(it)
			novo.Fator = "" // repetir é um pedido novo: a caixa de hoje
			novo.ValorUnit, novo.Desconto, novo.DescontoTipo, novo.TabelaID, novo.Lotes, novo.Detalhes = "", "", "", l.TabelaID, nil, ""
			// a quantidade é a da compra, na unidade; só volta como caixa se a caixa ainda existe e a quantidade fecha
			novo.EmbalagemID, novo.Quantidade = nil, l.Quantidade
			if caixas, ok := l.Caixas(); ok {
				novo.EmbalagemID, novo.Quantidade = l.EmbalagemID, caixas
			} else if l.Embalagem != "" {
				porUnidade = append(porUnidade, l.Nome+" era "+l.Embalagem+": entrou por unidade")
			}
			juntou := false
			for i := range in.Itens {
				var hoje *CartaoEmbalagem
				for _, c := range caixasHoje[novo.ItemID] {
					if novo.EmbalagemID != nil && c.ID == *novo.EmbalagemID {
						hoje = &c
					}
				}
				if in.Itens[i].ItemID == novo.ItemID && num.IgualPtr(in.Itens[i].EmbalagemID, novo.EmbalagemID) && caixaDeHoje(in.Itens[i], hoje) {
					in.Itens[i].Quantidade = num.DecOuZero(in.Itens[i].Quantidade).Add(num.DecOuZero(novo.Quantidade)).String()
					juntou = true
				}
			}
			if !juntou {
				in.Itens = append(in.Itens, novo)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	e.v.ClienteID = &id
	e.r.dizer("Repeti o " + qual + " (" + texto.Plural(repetidos, "item", "itens") + ", preços de hoje).")
	if len(fora) > 0 {
		e.r.dizer("Não incluídos: " + strings.Join(fora, ", ") + ".")
	}
	if len(porUnidade) > 0 {
		e.r.dizer(strings.Join(porUnidade, "; ") + ".")
	}
	cc, err := e.s.clienteCartao(ctx, e.v, id)
	if err == nil {
		e.r.cartao(Cartao{Tipo: TipoCliente, Titulo: "Cliente", Cliente: &cc})
	}
	return e.mostrarCarrinho(ctx)
}

// ---------- consulta de produto e estoque ----------

func (e *execucao) mostrar(ctx context.Context, c Comando) error {
	lista, err := e.s.buscarItens(ctx, e.v, c.Termo, 6)
	if err != nil {
		return err
	}
	if len(lista) == 0 {
		e.r.dizer("Nenhum produto encontrado com «" + c.Termo + "».")
		return nil
	}
	if c.Acao == AcaoEstoque {
		var partes []string
		for _, it := range lista[:min(len(lista), 3)] {
			partes = append(partes, it.Nome+": "+br.Quantidade(it.Estoque)+" "+it.UnidadeSigla)
		}
		e.r.dizer("Estoque nesta loja — " + strings.Join(partes, "; ") + ".")
	} else {
		e.r.dizer(texto.Plural(len(lista), "produto encontrado", "produtos encontrados") + ".")
	}
	e.r.cartao(Cartao{Tipo: TipoProdutos, Titulo: "Produtos", Produtos: e.s.produtoCartao(ctx, lista)})
	return nil
}

// ---------- resumo, confirmação e cancelamento ----------

func (e *execucao) resumo(ctx context.Context) error {
	est, p, err := e.s.montarEstado(ctx, e.v)
	if err != nil {
		return err
	}
	if p == nil && len(e.v.Soltos) > 0 {
		e.r.dizer("Cliente não informado: diga «cliente» e o nome para criar o orçamento.")
		return nil
	}
	if p == nil || len(p.Itens) == 0 {
		e.r.dizer("O pedido ainda não tem itens.")
		return nil
	}
	e.r.cartao(Cartao{Tipo: TipoResumo, Titulo: "Resumo do orçamento", Linhas: est.Itens, Total: est.Total, Texto: strings.TrimSpace(est.ClienteNome + " · " + est.Condicao), Link: est.Link})
	if e.v.ClienteID == nil {
		e.r.dizer("Falta o cliente: diga «cliente» e o nome.")
		return nil
	}
	e.v.Pendente = &pendente{Tipo: "confirmar", Versao: p.AtualizadoEm.UTC().Format("2006-01-02T15:04:05.000000Z")}
	e.r.cartao(Cartao{Tipo: TipoConfirmacao, Titulo: "Gerar orçamento", Texto: "Confira o resumo. Diga «confirmo» ou toque em Gerar orçamento.", Total: est.Total})
	e.r.dizer("Confira o resumo e confirme para gerar o orçamento.")
	return nil
}

func (e *execucao) confirmar(ctx context.Context) error {
	p, err := e.s.obterPedido(ctx, e.v)
	if err != nil {
		return err
	}
	if p == nil || len(p.Itens) == 0 {
		e.r.dizer("O pedido ainda não tem itens.")
		return nil
	}
	pd := e.v.Pendente
	if pd == nil || pd.Tipo != "confirmar" || pd.Versao != p.AtualizadoEm.UTC().Format("2006-01-02T15:04:05.000000Z") {
		// a confirmação só vale logo depois de a pessoa ver o resumo do pedido como ele está agora
		if pd != nil && pd.Tipo == "confirmar" {
			e.r.dizer("O pedido mudou desde o resumo.")
		}
		return e.resumo(ctx)
	}
	if e.v.ClienteID == nil {
		e.r.dizer("Falta o cliente: diga «cliente» e o nome.")
		return nil
	}
	if err := e.s.concluir(ctx, e.v, *p); err != nil {
		return err
	}
	est, _, _ := e.s.montarEstado(ctx, e.v)
	num := ""
	if p.NumeroOrcamento != nil {
		num = " nº " + strconv.FormatInt(*p.NumeroOrcamento, 10)
	}
	e.r.cartao(Cartao{Tipo: TipoSucesso, Titulo: "Orçamento" + num + " gerado", Texto: est.ClienteNome + " · " + est.Total, Total: est.Total, Link: "/orcamentos/" + p.ID.String()})
	e.r.dizer("Orçamento" + num + " gerado.")
	return nil
}

func (e *execucao) cancelar(ctx context.Context) error {
	p, err := e.s.obterPedido(ctx, e.v)
	if err != nil {
		return err
	}
	e.v.Estado, e.v.Pendente = "cancelado", nil
	if p != nil {
		if _, err := e.s.vendas.Excluir(ctx, vendas.Orcamento, []uuid.UUID{p.ID}); err != nil {
			e.r.dizer("A conversa foi encerrada, mas não foi possível excluir o rascunho (" + errMsg(err) + "). Ele continua em Orçamentos.")
			return nil
		}
	}
	e.r.dizer("Pedido cancelado. Nada foi gravado.")
	return nil
}

func errMsg(err error) string {
	if a, ok := apperr.As(err); ok {
		return a.Msg
	}
	return "erro"
}
