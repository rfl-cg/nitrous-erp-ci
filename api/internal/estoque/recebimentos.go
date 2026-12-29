package estoque

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- Recebimento parcial (OE-13) ----------
// A mercadoria de uma compra chega em partes. Cada recebimento dá entrada no estoque só do que chegou (movimento.Aplicar,
// origem "compra", ao mesmo custo unitário da compra, com a regra de custo da empresa), soma em compra_itens.qtd_recebida e
// deixa o saldo pendente. O Financeiro não muda: as contas a pagar seguem a compra inteira, conforme a situação (o
// vencimento é combinado com o fornecedor, não pela chegada). A compra que deu a entrada de uma vez pela situação continua
// como sempre; o recebimento parcial vale para compras em situação que não lança estoque.

const (
	permRecebimentoVer    = "estoque.compras.ver"
	permRecebimentoGravar = "estoque.compras.editar"
)

type RecebimentoItemInput struct {
	Ordem      int    `json:"ordem" minimum:"1" doc:"Nº da linha na compra"`
	Quantidade string `json:"quantidade" doc:"Quantidade recebida, na unidade da compra (até o pedido menos o já recebido)"`
	// OE-26: só para produto que controla lote; vazios usam o lote digitado na linha da compra
	Lote       string `json:"lote,omitempty" required:"false" maxLength:"40" doc:"Lote recebido (obrigatório se o produto controla lote e a linha da compra não o informa)"`
	Validade   string `json:"validade,omitempty" required:"false" doc:"Validade do lote, AAAA-MM-DD"`
	Fabricacao string `json:"fabricacao,omitempty" required:"false" doc:"Fabricação do lote, AAAA-MM-DD"`
	// YT-10: conferência cega
	Avaria string `json:"avaria,omitempty" required:"false" maxLength:"200" doc:"YT-10: observação de avaria desta linha (mercadoria danificada, caixa aberta...)"`
}

type RecebimentoInput struct {
	Itens      []RecebimentoItemInput `json:"itens,omitempty" required:"false" maxItems:"1000" doc:"Linhas recebidas. Vazio, com restante=true, recebe todo o saldo pendente"`
	Restante   bool                   `json:"restante,omitempty" required:"false" doc:"Receber todo o saldo pendente (ignora os itens). Não disponível na conferência cega"`
	NFeNumero  string                 `json:"nfe_numero,omitempty" required:"false" maxLength:"20" doc:"Nota fiscal que veio com esta entrega"`
	Observacao string                 `json:"observacao,omitempty" required:"false" maxLength:"4000" doc:"Observações do recebimento (até 4.000 caracteres)" jsonschema:"observações do recebimento, opcional (até 4.000 caracteres)"`
	// PERM-12
	CodigoGerente string `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Libera o que excede o teto mensal de compras do comprador (módulo de permissões ativo)"`
}

type LinhaARecebel struct {
	Ordem        int    `json:"ordem"`
	ItemID       string `json:"item_id"`
	Codigo       string `json:"codigo"`
	Nome         string `json:"nome"`
	Unidade      string `json:"unidade"`
	Pedido       string `json:"pedido" doc:"Quantidade da linha na compra (unidade da compra)"`
	Recebido     string `json:"recebido" doc:"Já recebido"`
	Pendente     string `json:"pendente" doc:"Quantidade ainda não recebida"`
	Fator        string `json:"fator" doc:"Unidades de estoque por unidade comprada"`
	EmEstoque    string `json:"pendente_estoque" doc:"Quantidade pendente, em unidades de estoque"`
	ControlaLote bool   `json:"controla_lote" doc:"OE-26: o produto controla lote; o recebimento informa o lote recebido"`
	Lote         string `json:"lote" doc:"OE-26: lote digitado na linha da compra (sugestão do recebimento)"`
	Validade     string `json:"validade"`
	Fabricacao   string `json:"fabricacao"`
	// YT-10: na conferência cega o pedido, o recebido e o pendente vêm vazios; só diz se a linha ainda espera mercadoria
	Maximo       string     `json:"maximo" doc:"REC-02: quantidade máxima que ainda pode ser recebida com a tolerância de recebimento da empresa (igual à pendente quando a tolerância é zero; vazia na conferência cega)"`
	AMais        string     `json:"recebido_a_mais" doc:"REC-02: a quantidade já recebida acima do pedido (zero se nada passou)"`
	Recebivel    bool       `json:"recebivel" doc:"A linha é de produto e ainda há quantidade pendente (também na conferência cega, que oculta as quantidades)"`
	CodigoBarras string     `json:"codigo_barras" doc:"Código de barras do produto (para o leitor casar a linha)"`
	FotoID       *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
}

type CompraParaRecebimento struct {
	CompraID        uuid.UUID       `json:"compra_id"`
	Numero          int64           `json:"numero"`
	Data            string          `json:"data"`
	FornecedorID    uuid.UUID       `json:"fornecedor_id"`
	FornecedorNome  string          `json:"fornecedor_nome"`
	LojaID          uuid.UUID       `json:"loja_id"`
	LojaNome        string          `json:"loja_nome"`
	SituacaoNome    string          `json:"situacao_nome"`
	Recebimento     string          `json:"recebimento" enum:"nao_se_aplica,pendente,em_parte,recebida"`
	ToleranciaPct   string          `json:"tolerancia_pct" doc:"REC-02: tolerância de recebimento da empresa, em % a mais do pedido (0 = não excede o pedido)"`
	PodeReceber     bool            `json:"pode_receber"`
	Motivo          string          `json:"motivo" doc:"Por que não é possível receber (quando pode_receber é falso)"`
	ConferenciaCega bool            `json:"conferencia_cega" doc:"YT-10: a loja da compra usa conferência cega: as quantidades do pedido não são exibidas; o responsável pelo recebimento informa a contagem"`
	Itens           []LinhaARecebel `json:"itens"`
}

type RecebimentoItem struct {
	Ordem       int        `json:"ordem"`
	CompraOrdem int        `json:"compra_ordem" doc:"Linha da compra"`
	ItemID      uuid.UUID  `json:"item_id"`
	Codigo      string     `json:"codigo"`
	Nome        string     `json:"nome"`
	Unidade     string     `json:"unidade"`
	Quantidade  string     `json:"quantidade" doc:"Na unidade da compra"`
	QtdEstoque  string     `json:"qtd_estoque" doc:"Na unidade de estoque (o que entrou no saldo)"`
	CustoUnit   string     `json:"custo_unit" doc:"Custo por unidade de estoque" sensivel:"custo"`
	Lote        string     `json:"lote" doc:"OE-26: lote recebido"`
	Validade    string     `json:"validade" doc:"OE-26: validade do lote"`
	QtdEsperada string     `json:"qtd_esperada" doc:"YT-10: o que a linha esperava receber quando a conferência cega foi feita (vazio fora dela)"`
	Avaria      string     `json:"avaria" doc:"YT-10: observação de avaria"`
	FotoID      *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
}

type Recebimento struct {
	CompraAtualizadoEm *time.Time `json:"compra_atualizado_em,omitempty" doc:"Versão da compra após gravar a ação"`

	ID              uuid.UUID         `json:"id"`
	Codigo          int64             `json:"codigo"`
	LojaID          uuid.UUID         `json:"loja_id"`
	LojaNome        string            `json:"loja_nome"`
	CompraID        uuid.UUID         `json:"compra_id"`
	CompraNumero    int64             `json:"compra_numero"`
	FornecedorID    uuid.UUID         `json:"fornecedor_id"`
	FornecedorNome  string            `json:"fornecedor_nome"`
	NFeNumero       string            `json:"nfe_numero"`
	Observacao      string            `json:"observacao"`
	Itens           []RecebimentoItem `json:"itens"`
	AtorNome        string            `json:"ator_nome"`
	RecebidoEm      time.Time         `json:"recebido_em"`
	ConferenciaCega bool              `json:"conferencia_cega" doc:"YT-10: a contagem foi feita às cegas"`
	Estornado       bool              `json:"estornado"`
	EstornadoEm     *time.Time        `json:"estornado_em"`
	EstornadoPor    string            `json:"estornado_por"`
}

type linhaReceb struct {
	ordem                   int
	it                      CompraItem
	pedido, recebido, fator decimal.Decimal
}

// pendente nunca é negativo: depois de uma sobra recebida (REC-02) a linha simplesmente não tem mais nada a esperar.
func (l linhaReceb) pendente() decimal.Decimal {
	if p := l.pedido.Sub(l.recebido); p.IsPositive() {
		return p
	}
	return decimal.Zero
}

// maximo é o que ainda pode chegar com a tolerância de recebimento (REC-02): pedido + tol %, cortado nas casas da quantidade (a
// tolerância nunca é estourada por arredondamento), menos o já recebido. Tolerância zero devolve o pendente, como sempre foi.
func (l linhaReceb) maximo(tolPct decimal.Decimal, casas int32) decimal.Decimal {
	pend := l.pendente()
	if !tolPct.IsPositive() {
		return pend
	}
	teto := l.pedido.Mul(decimal.NewFromInt(100).Add(tolPct)).Div(decimal.NewFromInt(100)).Truncate(casas)
	if m := teto.Sub(l.recebido); m.GreaterThan(pend) {
		return m
	}
	return pend
}

// aMais é a sobra já recebida acima do pedido (zero se o pedido não foi passado).
func (l linhaReceb) aMais() decimal.Decimal {
	if l.recebido.GreaterThan(l.pedido) {
		return l.recebido.Sub(l.pedido)
	}
	return decimal.Zero
}

func linhasRecebiveis(c Compra) []linhaReceb {
	out := make([]linhaReceb, 0, len(c.Itens))
	for i, it := range c.Itens {
		q, _, _, fator, r := it.Numeros()
		if !fator.IsPositive() {
			fator = decimal.NewFromInt(1)
		}
		out = append(out, linhaReceb{ordem: i + 1, it: it, pedido: q, recebido: r, fator: fator})
	}
	return out
}

// situacaoRecebe: a situação oculta da lista (como «Cancelada») não recebe mercadoria nem conta como «a chegar».
func situacaoVisivel(ctx context.Context, tx pgx.Tx, situacaoID uuid.UUID) (bool, error) {
	var v bool
	err := tx.QueryRow(ctx, `SELECT exibir_listagem FROM situacoes_compra WHERE id = $1`, situacaoID).Scan(&v)
	return v, err
}

func montarCompraParaRecebimento(ctx context.Context, tx pgx.Tx, c Compra) (CompraParaRecebimento, []linhaReceb, error) {
	linhas := linhasRecebiveis(c)
	v := CompraParaRecebimento{CompraID: c.ID, Numero: c.Numero, Data: c.DataEmissao, FornecedorID: c.FornecedorID, FornecedorNome: c.FornecedorNome,
		LojaID: c.LojaID, LojaNome: c.LojaNome, SituacaoNome: c.Situacao.Nome, Recebimento: c.Recebimento, PodeReceber: true, Itens: make([]LinhaARecebel, 0, len(linhas))}
	visivel, err := situacaoVisivel(ctx, tx, c.Situacao.ID)
	if err != nil {
		return v, nil, err
	}
	cfg, err := lerConfig(ctx, tx)
	if err != nil {
		return v, nil, err
	}
	v.ConferenciaCega = cfg.cegaNaLoja(c.LojaID)
	tol := cfg.toleranciaPct()
	v.ToleranciaPct = tol.String()
	prec, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return v, nil, err
	}
	casas := num.Casas(prec.Quantidades, 3)
	switch {
	case c.Tipo != "produto":
		v.PodeReceber, v.Motivo = false, "Só compras de produtos recebem mercadoria."
	case c.EstoqueLancado:
		v.PodeReceber, v.Motivo = false, fmt.Sprintf("A compra está em %s, que já deu entrada em todos os itens no estoque.", c.Situacao.Nome)
	case lancaEstoque(c.Situacao.Lancamento):
		v.PodeReceber, v.Motivo = false, fmt.Sprintf("A situação %s dá entrada no estoque automaticamente: para receber em partes, use uma situação que não lance estoque.", c.Situacao.Nome)
	case !visivel:
		v.PodeReceber, v.Motivo = false, fmt.Sprintf("A compra está em %s, que não recebe mercadoria.", c.Situacao.Nome)
	case c.Recebimento == "recebida":
		v.PodeReceber, v.Motivo = false, "Todos os itens desta compra já foram recebidos."
	}
	barras, err := codigosDeBarras(ctx, tx, linhas)
	if err != nil {
		return v, nil, err
	}
	for _, l := range linhas {
		pend := decimal.Zero
		if l.it.Tipo == "produto" {
			pend = l.pendente()
		}
		linha := LinhaARecebel{Ordem: l.ordem, ItemID: l.it.ItemID.String(), Codigo: l.it.Codigo, Nome: l.it.Nome, Unidade: l.it.Unidade,
			Pedido: l.pedido.String(), Recebido: l.recebido.String(), Pendente: pend.String(), Fator: l.fator.String(), EmEstoque: pend.Mul(l.fator).String(),
			ControlaLote: l.it.ControlaLote, Lote: l.it.Lote, Validade: l.it.LoteValidade, Fabricacao: l.it.LoteFabricacao,
			Maximo: l.maximo(tol, casas).String(), AMais: l.aMais().String(),
			Recebivel: pend.IsPositive(), CodigoBarras: barras[l.it.ItemID]}
		if v.ConferenciaCega { // YT-10: quem conta não vê o que era esperado
			linha.Pedido, linha.Recebido, linha.Pendente, linha.EmEstoque, linha.Maximo, linha.AMais = "", "", "", "", "", ""
		}
		v.Itens = append(v.Itens, linha)
	}
	if err := anexo.PreencherFotos(ctx, tx, v.Itens, func(l *LinhaARecebel) (uuid.UUID, **uuid.UUID) {
		id, _ := uuid.Parse(l.ItemID)
		return id, &l.FotoID
	}); err != nil {
		return v, nil, err
	}
	return v, linhas, nil
}

// codigosDeBarras: o código de barras de cada produto da compra (o leitor casa a linha por ele).
func codigosDeBarras(ctx context.Context, tx pgx.Tx, linhas []linhaReceb) (map[uuid.UUID]string, error) {
	ids := make([]uuid.UUID, 0, len(linhas))
	for _, l := range linhas {
		ids = append(ids, l.it.ItemID)
	}
	out := map[uuid.UUID]string{}
	rows, err := tx.Query(ctx, `SELECT id, coalesce(codigo_barras, '') FROM itens WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var cod string
		if err := rows.Scan(&id, &cod); err != nil {
			return nil, err
		}
		out[id] = cod
	}
	return out, rows.Err()
}

// semRecebimentoCompra impede editar ou excluir uma compra que já recebeu mercadoria em partes: refazer as linhas apagaria
// o que chegou. Estorne os recebimentos antes.
func semRecebimentoCompra(c Compra, acao string) error {
	if c.TemRecebimento {
		return apperr.Conflict(fmt.Sprintf("A compra nº %d tem recebimento de mercadoria: estorne os recebimentos antes de %s.", c.Numero, acao))
	}
	return nil
}

// marcarEstoqueLancadoPorRecebimentos: tudo chegou pelos recebimentos e a situação passou a lançar estoque. O estoque já
// entrou; a compra só passa a constar como lançada (o estorno de tudo, depois, desfaz também os recebimentos).
func marcarEstoqueLancadoPorRecebimentos(ctx context.Context, tx pgx.Tx, compraID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE compra_itens x SET custo_medio_aplicado = EXISTS (
			SELECT 1 FROM compra_recebimento_itens ri JOIN compra_recebimentos r ON r.id = ri.recebimento_id
			WHERE r.compra_id = x.compra_id AND r.estornado_em IS NULL AND ri.compra_ordem = x.ordem AND ri.custo_medio_aplicado)
		WHERE x.compra_id = $1 AND x.tipo = 'produto'`, compraID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE compras SET estoque_lancado = true WHERE id = $1`, compraID)
	return err
}

// desfazerRecebimentos marca todos os recebimentos como estornados e zera o recebido: o estoque que eles deram já saiu pelo
// estorno da compra inteira.
func desfazerRecebimentos(ctx context.Context, tx pgx.Tx, compraID uuid.UUID) error {
	p := authctx.Atual(ctx)
	if _, err := tx.Exec(ctx, `UPDATE compra_recebimentos SET estornado_em = now(), estornado_por = $2 WHERE compra_id = $1 AND estornado_em IS NULL`, compraID, num.Nz(p.Nome)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE compra_itens SET qtd_recebida = 0, custo_medio_aplicado = false WHERE compra_id = $1`, compraID)
	return err
}

// ---------- Leitura ----------

// RecebimentoDaCompra mostra, por linha, o que já chegou e o que falta.
func (s *Service) RecebimentoDaCompra(ctx context.Context, compraID uuid.UUID) (CompraParaRecebimento, error) {
	if err := perms.Require(ctx, permRecebimentoVer+"|"+permRecebimentoGravar); err != nil {
		return CompraParaRecebimento{}, err
	}
	var out CompraParaRecebimento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := obterCompra(ctx, tx, compraID, false)
		if err != nil {
			return err
		}
		out, _, err = montarCompraParaRecebimento(ctx, tx, c)
		return err
	})
	return out, err
}

const recebCols = `r.id, r.codigo, r.loja_id, l.nome, r.compra_id, c.numero, c.fornecedor_id, coalesce(p.razao_social, p.nome), coalesce(r.nfe_numero,''), coalesce(r.observacao,''),
	coalesce(r.ator_nome,''), r.created_at, r.estornado_em, coalesce(r.estornado_por,''), r.conferencia_cega`
const recebFrom = ` FROM compra_recebimentos r JOIN lojas l ON l.id = r.loja_id JOIN compras c ON c.id = r.compra_id JOIN pessoas p ON p.id = c.fornecedor_id`

func lerRecebimentos(ctx context.Context, tx pgx.Tx, onde string, arg any) ([]Recebimento, error) {
	// x:ok sql: onde/where é literal com $n passado pelos chamadores do pacote (todos constantes); valor em arg
	rows, err := tx.Query(ctx, `SELECT `+recebCols+recebFrom+` WHERE `+onde+` ORDER BY r.created_at DESC, r.codigo DESC`, arg)
	if err != nil {
		return nil, err
	}
	lista, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Recebimento, error) {
		var x Recebimento
		err := r.Scan(&x.ID, &x.Codigo, &x.LojaID, &x.LojaNome, &x.CompraID, &x.CompraNumero, &x.FornecedorID, &x.FornecedorNome, &x.NFeNumero, &x.Observacao,
			&x.AtorNome, &x.RecebidoEm, &x.EstornadoEm, &x.EstornadoPor, &x.ConferenciaCega)
		x.Estornado = x.EstornadoEm != nil
		return x, err
	})
	if err != nil {
		return nil, err
	}
	for i := range lista {
		if err := perms.RequireLoja(ctx, tx, lista[i].LojaID); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT x.ordem, x.compra_ordem, x.item_id, i.codigo, i.nome, coalesce(u.sigla,''), x.quantidade, x.qtd_estoque, x.custo_unit, coalesce(x.lote, ''), x.lote_validade, x.qtd_esperada, coalesce(x.avaria, ''), `+anexo.FotoItem("i.id", "i.pai_id")+`
			FROM compra_recebimento_itens x JOIN itens i ON i.id = x.item_id
			LEFT JOIN unidades u ON u.id = coalesce(i.unidade_id, (SELECT y.unidade_id FROM itens y WHERE y.id = i.pai_id))
			WHERE x.recebimento_id = $1 ORDER BY x.ordem`, lista[i].ID)
		if err != nil {
			return nil, err
		}
		lista[i].Itens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (RecebimentoItem, error) {
			var it RecebimentoItem
			var q, qe, cu decimal.Decimal
			var esp *decimal.Decimal
			var lval *time.Time
			err := r.Scan(&it.Ordem, &it.CompraOrdem, &it.ItemID, &it.Codigo, &it.Nome, &it.Unidade, &q, &qe, &cu, &it.Lote, &lval, &esp, &it.Avaria, &it.FotoID)
			it.Quantidade, it.QtdEstoque, it.CustoUnit, it.Validade = q.String(), qe.String(), cu.String(), dstr(lval)
			if esp != nil {
				it.QtdEsperada = esp.String()
			}
			return it, err
		})
		if err != nil {
			return nil, err
		}
	}
	// YT-10: loja com conferência cega: o custo unitário (que dá o valor da compra) fica escondido de quem não é da gerência
	if len(lista) > 0 && !perms.Has(ctx, permGerenciaCega) {
		cfg, err := lerConfig(ctx, tx)
		if err != nil {
			return nil, err
		}
		for i := range lista {
			if cfg.cegaNaLoja(lista[i].LojaID) {
				for k := range lista[i].Itens {
					lista[i].Itens[k].CustoUnit = ""
				}
			}
		}
	}
	return lista, nil
}

// RecebimentosDaCompra é o histórico de recebimentos da compra (do mais novo para o mais antigo, com os estornados).
func (s *Service) RecebimentosDaCompra(ctx context.Context, compraID uuid.UUID) ([]Recebimento, error) {
	if err := perms.Require(ctx, permRecebimentoVer); err != nil {
		return nil, err
	}
	out := []Recebimento{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := obterCompra(ctx, tx, compraID, false); err != nil { // 404 se não for desta empresa; confere a loja
			return err
		}
		var err error
		out, err = lerRecebimentos(ctx, tx, `r.compra_id = $1`, compraID)
		return err
	})
	if out == nil {
		out = []Recebimento{}
	}
	return out, err
}

// ---------- Registrar ----------

func (s *Service) RegistrarRecebimento(ctx context.Context, compraID uuid.UUID, in RecebimentoInput) (_ Recebimento, falha error) {
	defer func() { falha = acesso.SemQuantias(ctx, falha) }()
	if err := perms.Require(ctx, permRecebimentoGravar); err != nil {
		return Recebimento{}, err
	}
	if !in.Restante && len(in.Itens) == 0 {
		return Recebimento{}, apperr.Invalid(map[string]string{"itens": "Informe pelo menos um item recebido (ou receba o restante)."})
	}
	// a tag já recusa na API e no agente (MCP); aqui o teto vale para quem chama o service direto
	if utf8.RuneCountInString(in.Observacao) > texto.MaxObservacaoRecebimento {
		return Recebimento{}, apperr.Invalid(map[string]string{"observacao": "A observação, somada às descrições de avaria, passa de 4.000 caracteres. Encurte os textos."})
	}
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return Recebimento{}, err
	}
	var out Recebimento
	// Com Idempotency-Key, a repetição do mesmo pedido (resposta perdida) devolve o recebimento já gravado, sem nova entrada.
	err = idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		// a compra fica travada: dois recebimentos ao mesmo tempo esperam um pelo outro e nunca passam do pedido
		c, err := obterCompra(ctx, tx, compraID, true)
		if err != nil {
			return err
		}
		if err := aprovacao.ConferirRetrato(ctx, tx, compraID); err != nil { // Q14
			return err
		}
		ctx, err := aprovacao.ComTeto(ctx, tx, compraID)
		if err != nil {
			return err
		}
		if err := travaDaSituacao(ctx, tx, c, "registrar recebimento"); err != nil {
			return err
		}
		info, linhas, err := montarCompraParaRecebimento(ctx, tx, c)
		if err != nil {
			return err
		}
		if !info.PodeReceber {
			return apperr.Conflict(info.Motivo)
		}
		f := apperr.Fields{}
		type escolha struct {
			l      linhaReceb
			qtd    decimal.Decimal
			lote   *movimento.NovoLote
			avaria string
		}
		escolhas := []escolha{}
		ids := make([]uuid.UUID, 0, len(c.Itens))
		for _, it := range c.Itens {
			ids = append(ids, it.ItemID)
		}
		infoLote, err := movimento.InfoLotes(ctx, tx, ids...)
		if err != nil {
			return err
		}
		// OE-26: o lote vem do que o recebimento informa; sem informar, vale o digitado na linha da compra
		loteDe := func(campo string, l linhaReceb, cod, val, fab string) *movimento.NovoLote {
			if strings.TrimSpace(cod) == "" {
				cod, val, fab = l.it.Lote, l.it.LoteValidade, l.it.LoteFabricacao
			}
			return loteInformado(f, campo, infoLote[l.it.ItemID], true, cod, val, fab)
		}
		cfg, err := lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		tol := cfg.toleranciaPct()
		cega := info.ConferenciaCega
		if cega && in.Restante {
			return apperr.Invalid(map[string]string{"restante": "Esta loja confere o recebimento às cegas: informe o que foi contado em cada item."})
		}
		semChegar := []string{} // YT-10: linhas contadas com zero (avaria anotada, se houver)
		if in.Restante {
			for i, l := range linhas {
				if l.it.Tipo == "produto" && l.pendente().IsPositive() {
					escolhas = append(escolhas, escolha{l, l.pendente(), loteDe(fmt.Sprintf("itens.%d.", i), l, "", "", ""), ""})
				}
			}
		} else {
			precisao, err := num.LerPrecisao(ctx, tx)
			if err != nil {
				return err
			}
			casas := num.Casas(precisao.Quantidades, 3)
			for _, ct := range lerContagem(f, linhas, in.Itens, cega, precisao) {
				campo := fmt.Sprintf("itens.%d.", ct.indice)
				if !ct.qtd.IsPositive() { // só na conferência cega: nada chegou desta linha
					if ct.avaria != "" {
						semChegar = append(semChegar, fmt.Sprintf("%s: %s", ct.l.it.Nome, ct.avaria))
					}
					continue
				}
				limite := ct.l.maximo(tol, casas)       // REC-02: o pendente mais a tolerância da empresa (zero = só o pendente)
				if ct.qtd.GreaterThan(limite) && cega { // sem números: o pedido continua escondido até a contagem ser confirmada
					f.Add(campo+"quantidade", fmt.Sprintf("%s: a contagem excede o esperado pela compra. Refaça a contagem ou anote a sobra na observação.", ct.l.it.Nome))
					continue
				}
				if ct.qtd.GreaterThan(limite) {
					msg := fmt.Sprintf("%s: é possível receber no máximo %s (pedido %s, já recebido %s).", ct.l.it.Nome, limite.String(), ct.l.pedido.String(), ct.l.recebido.String())
					if tol.IsPositive() {
						msg = fmt.Sprintf("%s: é possível receber no máximo %s (pedido %s, já recebido %s, tolerância de %s%%).", ct.l.it.Nome, limite.String(), ct.l.pedido.String(), ct.l.recebido.String(), tol.String())
					}
					f.Add(campo+"quantidade", msg)
					continue
				}
				it := in.Itens[ct.indice]
				escolhas = append(escolhas, escolha{ct.l, ct.qtd, loteDe(campo, ct.l, it.Lote, it.Validade, it.Fabricacao), ct.avaria})
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if len(escolhas) == 0 {
			if cega && !in.Restante {
				return apperr.Conflict("A contagem não identificou nada a receber: nenhuma linha teve quantidade maior que zero.")
			}
			return apperr.Conflict("Não há nada pendente para receber nesta compra.")
		}
		// a mercadoria que chega dá entrada no estoque da compra: acima da alçada (OE-19), só com a compra aprovada. A aprovação não
		// é gasta aqui (vários recebimentos valem a mesma); quem a gasta é a mudança para uma situação que lança.
		total, _ := decimal.NewFromString(c.Total)
		if err := aprovacao.Exigir(ctx, tx, aprovacao.Consulta{Tipo: aprovacao.Compra, Loja: c.LojaID, AlvoID: c.ID, Valor: total}); err != nil {
			return err
		}
		// o estoque de hoje pode estar fechado (mesma regra do ajuste e da devolução)
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
			return err
		}
		loja := c.LojaID
		codigo, err := db.NextCodigo(ctx, tx, "recebimento_compra:"+loja.String())
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		p := authctx.Atual(ctx)
		obs := strings.TrimSpace(in.Observacao)
		for _, x := range semChegar { // a avaria de uma linha que não chegou não tem linha de recebimento onde ficar: vai na observação
			obs = strings.TrimSpace(obs + "\nAvaria em item não recebido: " + x)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO compra_recebimentos (id, tenant_id, loja_id, codigo, compra_id, nfe_numero, observacao, ator_nome, created_by, conferencia_cega)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)`, id, loja, codigo, c.ID, num.Nz(in.NFeNumero), num.Nz(obs), num.Nz(p.Nome), p.AtorID(), cega); err != nil {
			return err
		}
		medio := cfg.CustoCompra == "medio"
		for i, e := range escolhas {
			_, sub, rat, _, _ := e.l.it.Numeros()
			// o custo por unidade de estoque é o da compra inteira (subtotal + rateio ÷ quantidade em estoque): igual em todo recebimento
			entrada := entradaDe(e.l.pedido, sub, rat, e.l.fator, e.l.it.ItemID)
			m := movCompra{itemID: e.l.it.ItemID, qtd: e.qtd.Mul(e.l.fator), custo: entrada.custo, medio: medio}
			saldo, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: loja, ItemID: m.itemID, Tipo: movimento.Entrada, Qtd: m.qtd, Custo: m.custo,
				Origem: "compra", OrigemID: &c.ID, Numero: c.Numero, Entidade: c.FornecedorFantasia,
				Desc: fmt.Sprintf("Recebimento nº %d da compra nº %d", codigo, c.Numero), SoSeMovimenta: true,
				Lote: e.lote, ExigeLote: true, RefID: &id})
			if err != nil {
				return err
			}
			var lcod *string
			var lval, lfab *time.Time
			if e.lote != nil {
				lcod, lval, lfab = &e.lote.Codigo, e.lote.Validade, e.lote.Fabricacao
			}
			if err := atualizarCusto(ctx, tx, cfg.CustoCompra, loja, m, saldo, movimento.Mudanca{OrigemID: &c.ID, Numero: c.Numero, Desc: fmt.Sprintf("Recebimento nº %d da compra nº %d", codigo, c.Numero)}); err != nil {
				return err
			}
			var esperada *string // YT-10: guarda o que a linha esperava, para a divergência da conferência cega aparecer depois
			if cega {
				v := e.l.pendente().String()
				esperada = &v
			}
			if _, err := tx.Exec(ctx, `INSERT INTO compra_recebimento_itens (tenant_id, recebimento_id, ordem, compra_ordem, item_id, quantidade, qtd_estoque, custo_unit, custo_medio_aplicado, lote, lote_validade, lote_fabricacao, qtd_esperada, avaria)
				VALUES (app_tenant(), $1, $2, $3, $4, $5::numeric, $6::numeric, $7::numeric, $8, $9, $10, $11, $12::numeric, $13)`,
				id, i+1, e.l.ordem, m.itemID, e.qtd.String(), m.qtd.String(), m.custo.String(), medio, lcod, lval, lfab, esperada, num.Nz(e.avaria)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE compra_itens SET qtd_recebida = qtd_recebida + $3::numeric, custo_medio_aplicado = custo_medio_aplicado OR $4 WHERE compra_id = $1 AND ordem = $2`,
				c.ID, e.l.ordem, e.qtd.String(), medio); err != nil {
				return err
			}
		}
		versao, err := tocarCompra(ctx, tx, c.ID)
		if err != nil {
			return err
		}
		dados := map[string]any{"recebimento": codigo, "itens": len(escolhas)}
		if cega {
			dados["conferencia_cega"] = true
		}
		if err := audit.Log(ctx, tx, "compra", c.ID, "recebimento_registrado", dados); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "recebimento_compra", id, "criado", map[string]any{"codigo": codigo, "compra": c.Numero, "itens": len(escolhas)}); err != nil {
			return err
		}
		if err := acertarTetoRecebimento(ctx, tx, c); err != nil {
			return aprovacao.FaltaNoTeto(err, c.ID, aprovacao.Compra, "")
		}
		lista, err := lerRecebimentos(ctx, tx, `r.id = $1`, id)
		if err != nil {
			return err
		}
		out = lista[0]
		out.CompraAtualizadoEm = &versao
		return nil
	})
	return out, err
}

// ---------- Estornar ----------

// EstornarRecebimento desfaz uma chegada: o estoque sai pelo mesmo custo (e o custo médio perde a parte dela) e a linha volta a
// ficar pendente. Não vale se parte do que chegou já foi devolvida ao fornecedor (OE-20) além do que sobraria recebido.
func (s *Service) EstornarRecebimento(ctx context.Context, compraID, recebimentoID uuid.UUID) (_ Recebimento, falha error) {
	defer func() { falha = acesso.SemQuantias(ctx, falha) }()
	if err := perms.Require(ctx, permRecebimentoGravar); err != nil {
		return Recebimento{}, err
	}
	var out Recebimento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := obterCompra(ctx, tx, compraID, true)
		if err != nil {
			return err
		}
		if err := travaDaSituacao(ctx, tx, c, "estornar recebimento"); err != nil {
			return err
		}
		var estornado bool
		var codigo int64
		if err := tx.QueryRow(ctx, `SELECT estornado_em IS NOT NULL, codigo FROM compra_recebimentos WHERE id = $1 AND compra_id = $2 FOR UPDATE`, recebimentoID, compraID).Scan(&estornado, &codigo); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Recebimento")
			}
			return err
		}
		if estornado {
			return apperr.Conflict(fmt.Sprintf("O recebimento nº %d já foi estornado.", codigo))
		}
		if c.EstoqueLancado {
			return apperr.Conflict(fmt.Sprintf("A compra está em %s, que já deu entrada em todos os itens: altere a situação para uma que não lance estoque para desfazer os recebimentos.", c.Situacao.Nome))
		}
		rows, err := tx.Query(ctx, `SELECT compra_ordem, item_id, quantidade, qtd_estoque, custo_unit, custo_medio_aplicado FROM compra_recebimento_itens WHERE recebimento_id = $1 ORDER BY ordem`, recebimentoID)
		if err != nil {
			return err
		}
		type linha struct {
			ordem            int
			item             uuid.UUID
			qtd, qtdE, custo decimal.Decimal
			medio            bool
		}
		itens, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (linha, error) {
			var l linha
			err := r.Scan(&l.ordem, &l.item, &l.qtd, &l.qtdE, &l.custo, &l.medio)
			return l, err
		})
		if err != nil {
			return err
		}
		devolvido := map[int]decimal.Decimal{}
		drows, err := tx.Query(ctx, `SELECT di.compra_ordem, sum(di.quantidade) FROM devolucao_compra_itens di JOIN devolucoes_compra d ON d.id = di.devolucao_id WHERE d.compra_id = $1 GROUP BY di.compra_ordem`, compraID)
		if err != nil {
			return err
		}
		for drows.Next() {
			var o int
			var q decimal.Decimal
			if err := drows.Scan(&o, &q); err != nil {
				drows.Close()
				return err
			}
			devolvido[o] = q
		}
		drows.Close()
		if err := drows.Err(); err != nil {
			return err
		}
		for _, l := range itens {
			_, _, _, _, atual := c.Itens[l.ordem-1].Numeros()
			if atual.Sub(l.qtd).LessThan(devolvido[l.ordem]) {
				return apperr.Conflict(fmt.Sprintf("%s: parte do recebido já foi devolvida ao fornecedor (devolvido %s, recebido %s): não é possível estornar este recebimento.", c.Itens[l.ordem-1].Nome, devolvido[l.ordem].String(), atual.String()))
			}
		}
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
			return err
		}
		for _, l := range itens {
			m := movCompra{itemID: l.item, qtd: l.qtdE, custo: l.custo, medio: l.medio}
			if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: c.LojaID, ItemID: l.item, Tipo: movimento.Saida, Qtd: m.qtd, Custo: m.custo,
				Origem: "estorno_compra", OrigemID: &c.ID, Numero: c.Numero, Entidade: c.FornecedorFantasia,
				Desc: fmt.Sprintf("Estorno do recebimento nº %d da compra nº %d", codigo, c.Numero), SoSeMovimenta: true, PermiteNegativo: true,
				DeDoc: true, RefID: &recebimentoID, LoteNegativoTemp: true}); err != nil {
				return err
			}
			if err := reverterCustoMedio(ctx, tx, c.LojaID, m, movimento.Mudanca{Origem: movimento.CustoEstornoCompra, OrigemID: &c.ID, Numero: c.Numero, Desc: fmt.Sprintf("Estorno do recebimento nº %d da compra nº %d", codigo, c.Numero)}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE compra_itens SET qtd_recebida = qtd_recebida - $3::numeric WHERE compra_id = $1 AND ordem = $2`, c.ID, l.ordem, l.qtd.String()); err != nil {
				return err
			}
		}
		p := authctx.Atual(ctx)
		if _, err := tx.Exec(ctx, `UPDATE compra_recebimentos SET estornado_em = now(), estornado_por = $2 WHERE id = $1`, recebimentoID, num.Nz(p.Nome)); err != nil {
			return err
		}
		// a marca do custo médio da linha vale só enquanto algum recebimento ativo o atualizou
		if _, err := tx.Exec(ctx, `UPDATE compra_itens x SET custo_medio_aplicado = EXISTS (
				SELECT 1 FROM compra_recebimento_itens ri JOIN compra_recebimentos r ON r.id = ri.recebimento_id
				WHERE r.compra_id = x.compra_id AND r.estornado_em IS NULL AND ri.compra_ordem = x.ordem AND ri.custo_medio_aplicado)
			WHERE x.compra_id = $1 AND x.tipo = 'produto'`, c.ID); err != nil {
			return err
		}
		if err := movimento.ConferirLotes(ctx, tx); err != nil {
			return err
		}
		versao, err := tocarCompra(ctx, tx, c.ID)
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "compra", c.ID, "recebimento_estornado", map[string]any{"recebimento": codigo}); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "recebimento_compra", recebimentoID, "estornado", map[string]any{"codigo": codigo, "compra": c.Numero}); err != nil {
			return err
		}
		if err := acertarTetoRecebimento(ctx, tx, c); err != nil {
			return err
		}
		lista, err := lerRecebimentos(ctx, tx, `r.id = $1`, recebimentoID)
		if err != nil {
			return err
		}
		out = lista[0]
		out.CompraAtualizadoEm = &versao
		return nil
	})
	return out, err
}

// ---------- A chegar ----------

type FiltroAChegar struct {
	LojaID       string `query:"loja_id" doc:"Padrão: loja atual"`
	FornecedorID string `query:"fornecedor_id"`
	ItemID       string `query:"item_id"`
	Page         int    `query:"page" default:"1" minimum:"1"`
	PerPage      int    `query:"per_page" minimum:"1" maximum:"500"`
}

// LinhaAChegar: nas lojas com conferência cega (YT-10) pedido, recebido, falta e falta_estoque vêm vazios.
type LinhaAChegar struct {
	CompraID       uuid.UUID  `json:"compra_id"`
	CompraNumero   int64      `json:"compra_numero"`
	Data           string     `json:"data" doc:"Emissão da compra"`
	SituacaoNome   string     `json:"situacao_nome"`
	FornecedorID   uuid.UUID  `json:"fornecedor_id"`
	FornecedorNome string     `json:"fornecedor_nome"`
	Ordem          int        `json:"ordem" doc:"Linha da compra"`
	ItemID         uuid.UUID  `json:"item_id"`
	Codigo         string     `json:"codigo"`
	Nome           string     `json:"nome"`
	Unidade        string     `json:"unidade"`
	Pedido         string     `json:"pedido" doc:"Na unidade da compra"`
	Recebido       string     `json:"recebido"`
	Falta          string     `json:"falta" doc:"Quantidade pendente, na unidade da compra"`
	FaltaEstoque   string     `json:"falta_estoque" doc:"Quantidade pendente, em unidades de estoque"`
	FotoID         *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
}

// aChegarFrom: linhas de produto de compras abertas (não lançadas, em situação visível) que ainda têm saldo a receber.
const aChegarFrom = ` FROM compra_itens x JOIN compras c ON c.id = x.compra_id JOIN situacoes_compra s ON s.id = c.situacao_id
	JOIN pessoas p ON p.id = c.fornecedor_id JOIN itens i ON i.id = x.item_id`

// Mesma conta da função SQL app_compra_com_saldo (migration 1260), usada por «Compras atrasadas»; TestCompraComSaldoIgualAChegar as compara.
const aChegarWhere = ` c.deleted_at IS NULL AND c.tipo = 'produto' AND NOT c.estoque_lancado AND s.exibir_listagem AND x.tipo = 'produto' AND x.quantidade > x.qtd_recebida`

// ACheagar lista o que ainda falta chegar nas compras abertas da loja (OE-13).
func (s *Service) AChegar(ctx context.Context, fl FiltroAChegar) (Pagina[LinhaAChegar], error) {
	if err := perms.Require(ctx, permRecebimentoVer); err != nil {
		return Pagina[LinhaAChegar]{}, err
	}
	page, perPage := s.paginar(ctx, fl.Page, fl.PerPage)
	out := Pagina[LinhaAChegar]{Items: []LinhaAChegar{}, Page: page, PerPage: perPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		cega := false // YT-10: na conferência cega o pedido não aparece nem aqui (a gerência vê)
		if !perms.Has(ctx, permGerenciaCega) {
			cfg, err := lerConfig(ctx, tx)
			if err != nil {
				return err
			}
			cega = cfg.cegaNaLoja(loja)
		}
		c := db.NovasCondicoes(aChegarWhere, "c.loja_id = $1").ComArgs(loja)
		f := apperr.Fields{}
		if id, ok := db.IDFiltro(f, "fornecedor_id", fl.FornecedorID); ok {
			c.Add("c.fornecedor_id = ?", id)
		}
		if id, ok := db.IDFiltro(f, "item_id", fl.ItemID); ok {
			c.Add("x.item_id = ?", id)
		}
		if err := f.Err(); err != nil {
			return err
		}
		w := " WHERE " + strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*)`+aChegarFrom+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT c.id, c.numero, c.data_emissao, s.nome, c.fornecedor_id, coalesce(p.razao_social, p.nome), x.ordem, x.item_id, i.codigo, i.nome, x.unidade,
				x.quantidade, x.qtd_recebida, x.quantidade - x.qtd_recebida, (x.quantidade - x.qtd_recebida) * x.fator, `+anexo.FotoItem("i.id", "i.pai_id")+aChegarFrom+w+
			` ORDER BY c.data_emissao, c.numero, x.ordem`+db.Janela{Page: page, Per: perPage}.SQL(), c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (LinhaAChegar, error) {
			var l LinhaAChegar
			var d time.Time
			var ped, rec, falta, faltaE decimal.Decimal
			err := r.Scan(&l.CompraID, &l.CompraNumero, &d, &l.SituacaoNome, &l.FornecedorID, &l.FornecedorNome, &l.Ordem, &l.ItemID, &l.Codigo, &l.Nome, &l.Unidade, &ped, &rec, &falta, &faltaE, &l.FotoID)
			l.Data, l.Pedido, l.Recebido, l.Falta, l.FaltaEstoque = d.Format("2006-01-02"), ped.String(), rec.String(), falta.String(), faltaE.String()
			if cega {
				l.Pedido, l.Recebido, l.Falta, l.FaltaEstoque = "", "", "", ""
			}
			return l, err
		})
		return err
	})
	return out, err
}

// ---------- Conferência cega (YT-10) ----------
// A loja pode conferir a mercadoria às cegas: a tela não mostra o pedido, a pessoa informa o que contou (com o leitor de código ou
// digitando) e anota a avaria. As divergências só aparecem depois de confirmar a contagem (Conferir, que não grava nada); o estoque
// só entra quando o recebimento é registrado, do mesmo jeito de sempre (RegistrarRecebimento). O financeiro continua como está.

type contagem struct {
	indice int // posição no que foi enviado
	l      linhaReceb
	qtd    decimal.Decimal
	avaria string
}

// lerContagem valida as linhas informadas (existe, uma vez só, produto, quantidade) e devolve o que foi contado. Fora da conferência
// cega a quantidade é maior que zero; nela zero vale («não chegou») e toda linha que ainda espera mercadoria precisa ser informada.
func lerContagem(f apperr.Fields, linhas []linhaReceb, itens []RecebimentoItemInput, cega bool, precisao num.Precisao) []contagem {
	out := []contagem{}
	vistos := map[int]bool{}
	for i, it := range itens {
		campo := fmt.Sprintf("itens.%d.", i)
		if it.Ordem < 1 || it.Ordem > len(linhas) {
			f.Add(campo+"ordem", "Esta linha não existe na compra.")
			continue
		}
		if vistos[it.Ordem] {
			f.Add(campo+"ordem", "Esta linha foi informada duas vezes.")
			continue
		}
		vistos[it.Ordem] = true
		l := linhas[it.Ordem-1]
		q := precisao.Quantidade(f, campo+"quantidade", it.Quantidade)
		switch {
		case q.IsNegative():
			f.Add(campo+"quantidade", "A quantidade não pode ser negativa.")
			continue
		case !q.IsPositive() && !cega:
			f.Add(campo+"quantidade", num.MsgQuantidadePositiva) // a contagem cega aceita zero: a regra fica aqui, a mensagem vem de num
			continue
		}
		if l.it.Tipo != "produto" {
			f.Add(campo+"ordem", fmt.Sprintf("%s é um serviço: não há mercadoria para receber.", l.it.Nome))
			continue
		}
		num.QuantidadeBase(f, campo+"quantidade", q, l.fator, num.CasasQuantidadeArmazenada) // ROB-125: o que chegou, na unidade base, não pode virar zero
		out = append(out, contagem{i, l, q, strings.TrimSpace(it.Avaria)})
	}
	if cega {
		for _, l := range linhas {
			if l.it.Tipo == "produto" && l.pendente().IsPositive() && !vistos[l.ordem] {
				f.Add("itens", fmt.Sprintf("%s: informe a contagem (zero, se não foi recebido).", l.it.Nome))
			}
		}
	}
	return out
}

type DivergenciaRecebimento struct {
	Ordem     int    `json:"ordem"`
	Nome      string `json:"nome"`
	Unidade   string `json:"unidade"`
	Pendente  string `json:"pendente" doc:"O que a linha esperava receber (pedido menos o já recebido)"`
	Contado   string `json:"contado"`
	Diferenca string `json:"diferenca" doc:"Contado menos esperado (negativo = faltou)"`
	Situacao  string `json:"situacao" enum:"ok,falta,sobra"`
	Avaria    string `json:"avaria"`
}

type ConferenciaRecebimento struct {
	Divergencias   []DivergenciaRecebimento `json:"linhas" doc:"Uma por linha contada, na ordem da compra"`
	TemDivergencia bool                     `json:"tem_divergencia" doc:"Alguma linha com falta ou sobra"`
	PodeLancar     bool                     `json:"pode_lancar" doc:"É possível registrar o recebimento com esta contagem (nenhuma quantidade excede o pedido e há ao menos uma linha recebida)"`
	Motivo         string                   `json:"motivo" doc:"Por que não é possível lançar (quando pode_lancar é falso)"`
}

// ConferirRecebimento compara a contagem com o que a compra esperava, sem gravar nada. Quem confirma a contagem vê as divergências
// aqui e só então registra o recebimento.
func (s *Service) ConferirRecebimento(ctx context.Context, compraID uuid.UUID, in RecebimentoInput) (ConferenciaRecebimento, error) {
	if err := perms.Require(ctx, permRecebimentoGravar); err != nil {
		return ConferenciaRecebimento{}, err
	}
	if len(in.Itens) == 0 {
		return ConferenciaRecebimento{}, apperr.Invalid(map[string]string{"itens": "Informe a contagem de pelo menos um item."})
	}
	out := ConferenciaRecebimento{Divergencias: []DivergenciaRecebimento{}, PodeLancar: true}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := obterCompra(ctx, tx, compraID, false)
		if err != nil {
			return err
		}
		info, linhas, err := montarCompraParaRecebimento(ctx, tx, c)
		if err != nil {
			return err
		}
		if !info.PodeReceber {
			return apperr.Conflict(info.Motivo)
		}
		f := apperr.Fields{}
		precisao, err := num.LerPrecisao(ctx, tx)
		if err != nil {
			return err
		}
		contados := lerContagem(f, linhas, in.Itens, info.ConferenciaCega, precisao)
		if err := f.Err(); err != nil {
			return err
		}
		cfg, err := lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		tol, casas := cfg.toleranciaPct(), num.Casas(precisao.Quantidades, 3)
		chegou := false
		for _, ct := range contados {
			pend := ct.l.pendente()
			d := DivergenciaRecebimento{Ordem: ct.l.ordem, Nome: ct.l.it.Nome, Unidade: ct.l.it.Unidade, Pendente: pend.String(), Contado: ct.qtd.String(),
				Diferenca: ct.qtd.Sub(pend).String(), Situacao: "ok", Avaria: ct.avaria}
			switch {
			case ct.qtd.LessThan(pend):
				d.Situacao = "falta"
			case ct.qtd.GreaterThan(pend):
				d.Situacao = "sobra"
				if limite := ct.l.maximo(tol, casas); ct.qtd.GreaterThan(limite) && out.PodeLancar { // REC-02: a sobra dentro da tolerância ainda lança
					out.PodeLancar = false
					out.Motivo = fmt.Sprintf("%s: a contagem (%s) excede o pendente de recebimento (%s). Refaça a contagem ou anote a sobra na observação.", ct.l.it.Nome, ct.qtd.String(), limite.String())
				}
			}
			if d.Situacao != "ok" {
				out.TemDivergencia = true
			}
			if ct.qtd.IsPositive() {
				chegou = true
			}
			out.Divergencias = append(out.Divergencias, d)
		}
		if out.PodeLancar && !chegou {
			out.PodeLancar, out.Motivo = false, "Nenhuma linha teve quantidade maior que zero."
		}
		return nil
	})
	return out, err
}
