package estoque

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/db"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// OE-21: custo médio por loja e histórico de reavaliação.
// Tudo aqui é custo: só quem tem relatorios.custos.ver lê (S-08). Reavaliar pede estoque.custo.reavaliar; o custo de antes e o efeito no valor só voltam para quem vê custos.
// A regra do custo (como cada movimento muda o custo da loja) mora em estoque/movimento/custo.go.

const (
	permReavaliarCusto = "estoque.custo.reavaliar"
	msgSemPermCusto    = "Você não tem permissão para ver custos."
)

func exigirVerCusto(ctx context.Context) error {
	if !perms.PodeVerCustos(ctx) {
		return apperr.Forbidden(msgSemPermCusto)
	}
	return nil
}

// CustoLojaRef é uma loja das colunas da tela.
type CustoLojaRef struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
	CNPJ string    `json:"cnpj"`
}

// CustoNaLoja é o custo de um produto numa loja.
type CustoNaLoja struct {
	LojaID  uuid.UUID `json:"loja_id"`
	Custo   string    `json:"custo" doc:"Custo médio vigente na loja, 4 casas" sensivel:"custo"`
	Proprio bool      `json:"proprio" doc:"Falso: a loja ainda não tem custo próprio e usa o do cadastro"`
	Saldo   string    `json:"saldo"`
	Valor   string    `json:"valor" doc:"Saldo × custo, 2 casas"`
}

// CustoProduto é uma linha da tela «Custo por loja».
type CustoProduto struct {
	ItemID       uuid.UUID     `json:"item_id"`
	Codigo       string        `json:"codigo"`
	Nome         string        `json:"nome"`
	Unidade      string        `json:"unidade"`
	Grupo        string        `json:"grupo"`
	Lojas        []CustoNaLoja `json:"lojas" doc:"Uma entrada por loja de CustosLista.lojas, na mesma ordem"`
	Diferente    bool          `json:"diferente" doc:"As lojas têm custos diferentes"`
	DiferencaPct string        `json:"diferenca_pct" doc:"Maior diferença das outras lojas em relação à primeira, em %; vazio com apenas uma loja ou custo zero"`
	FotoID       *uuid.UUID    `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
}

type CustoValorLoja struct {
	LojaID uuid.UUID `json:"loja_id"`
	Nome   string    `json:"nome"`
	Valor  string    `json:"valor" doc:"Valor do estoque da loja: Σ saldo × custo da loja"`
}

type CustosResumo struct {
	ValorPorLoja     []CustoValorLoja `json:"valor_por_loja"`
	Conferidos       int              `json:"conferidos" doc:"Produtos com saldo ou custo registrado em alguma loja"`
	ComDiferenca     int              `json:"com_diferenca" doc:"Conferidos com custo diferente entre as lojas"`
	Reavaliacoes30Di int              `json:"reavaliacoes_30_dias"`
}

// FiltroCustos é a lista «Custo por loja».
type FiltroCustos struct {
	Q           string `query:"q" doc:"Busca por nome, código ou código de barras"`
	GrupoID     string `query:"grupo_id" doc:"Categoria (grupo de produtos)"`
	SoDiferenca bool   `query:"so_diferenca" doc:"Só produtos com custo diferente entre as lojas"`
	Page        int    `query:"page" default:"1" minimum:"1"`
	PerPage     int    `query:"per_page" minimum:"1" maximum:"500"`
}

type CustosLista struct {
	Lojas   []CustoLojaRef `json:"lojas" doc:"As lojas que o usuário vê; a loja ativa vem primeiro"`
	Items   []CustoProduto `json:"items"`
	Total   int            `json:"total"`
	Page    int            `json:"page"`
	PerPage int            `json:"per_page"`
	Resumo  CustosResumo   `json:"resumo"`
}

const (
	custoCadastroSQL    = movimento.CustoCadastroSQL
	filtroProdutosCusto = ` i.tipo = 'produto' AND i.deleted_at IS NULL AND NOT i.possui_variacoes`
	valorEstoqueSQL     = `il.atual * coalesce(il.custo_medio, ` + custoCadastroSQL + `)`
	fromValorEstoqueSQL = ` FROM item_lojas il JOIN itens i ON i.id = il.item_id`
)

// ResumoValorEstoque reúne o total a custo e as contagens do estoque valorizado.
type ResumoValorEstoque struct {
	Valor         decimal.Decimal
	Itens         int
	CustoCadastro int
}

// ValorEstoque soma o estoque a custo nas lojas visíveis e selecionadas.
func (s *Service) ValorEstoque(ctx context.Context, selecionadas []uuid.UUID, filtrar bool) (ResumoValorEstoque, error) {
	var out ResumoValorEstoque
	if err := perms.Require(ctx, "relatorios.custos.ver"); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, err := lojasVisiveis(ctx, tx)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(lojas))
		for _, l := range lojas {
			if !filtrar || slices.Contains(selecionadas, l.ID) {
				ids = append(ids, l.ID)
			}
		}
		return tx.QueryRow(ctx, `SELECT coalesce(sum(`+valorEstoqueSQL+`), 0),
			count(DISTINCT il.item_id) FILTER (WHERE il.atual <> 0),
			count(DISTINCT il.item_id) FILTER (WHERE il.atual <> 0 AND il.custo_medio IS NULL)`+fromValorEstoqueSQL+
			` WHERE il.loja_id = ANY($1) AND`+filtroProdutosCusto, ids).Scan(&out.Valor, &out.Itens, &out.CustoCadastro)
	})
	return out, err
}

// lojasVisiveis devolve as lojas (ativas) que o usuário vê, a loja ativa primeiro.
func lojasVisiveis(ctx context.Context, tx pgx.Tx) ([]CustoLojaRef, error) {
	ids, todas, err := perms.Lojas(ctx, tx)
	if err != nil {
		return nil, err
	}
	p := authctx.Atual(ctx)
	var filtro []uuid.UUID
	if !todas {
		filtro = ids
		if filtro == nil {
			filtro = []uuid.UUID{}
		}
	}
	rows, err := tx.Query(ctx, `SELECT id, nome, coalesce(cnpj, '') FROM lojas WHERE ativo AND ($1::uuid[] IS NULL OR id = ANY($1)) ORDER BY (id = $2) DESC, nome, id`, filtro, p.LojaID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[CustoLojaRef])
}

func idsDe(ls []CustoLojaRef) []uuid.UUID {
	return num.IDs(ls, func(l CustoLojaRef) uuid.UUID { return l.ID })
}

// diferencaPct: a maior diferença (em %) das outras lojas em relação à primeira.
func diferencaPct(custos []decimal.Decimal) (string, bool) {
	if len(custos) < 2 {
		return "", false
	}
	dif := false
	var melhor decimal.Decimal
	for _, c := range custos[1:] {
		if !c.Equal(custos[0]) {
			dif = true
		}
		if custos[0].IsPositive() {
			d := c.Sub(custos[0]).Div(custos[0]).Mul(decimal.NewFromInt(100))
			if d.Abs().GreaterThan(melhor.Abs()) {
				melhor = d
			}
		}
	}
	if !custos[0].IsPositive() || !dif {
		return "", dif
	}
	return melhor.StringFixed(1), dif
}

// ListarCustos devolve o custo médio de cada produto em cada loja que o usuário vê.
func (s *Service) ListarCustos(ctx context.Context, fl FiltroCustos) (CustosLista, error) {
	if err := exigirVerCusto(ctx); err != nil {
		return CustosLista{}, err
	}
	page, per := s.paginar(ctx, fl.Page, fl.PerPage)
	out := CustosLista{Items: []CustoProduto{}, Page: page, PerPage: per, Lojas: []CustoLojaRef{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, err := lojasVisiveis(ctx, tx)
		if err != nil {
			return err
		}
		out.Lojas = lojas
		out.Resumo.ValorPorLoja = []CustoValorLoja{}
		lids := idsDe(lojas)
		var grupo *uuid.UUID
		f := apperr.Fields{}
		g, temGrupo := db.IDFiltro(f, "grupo_id", fl.GrupoID)
		if err := f.Err(); err != nil {
			return err
		}
		if temGrupo {
			if err := confereGrupo(ctx, tx, g); err != nil {
				return err
			}
			grupo = &g
		}
		q := strings.TrimSpace(fl.Q)
		filtroItens := filtroProdutosCusto + `
			AND ($2 = '' OR i.busca LIKE $5 OR upper(i.codigo) LIKE upper($6) OR coalesce(i.codigo_barras, '') = $3)
			AND ($4::uuid IS NULL OR coalesce(i.grupo_id, (SELECT p.grupo_id FROM itens p WHERE p.id = i.pai_id)) = $4)`
		// n = lojas em que o produto tem saldo ou custo próprio (sem elas o produto não entra); o menor e o maior custo contam todas as lojas
		// visíveis (a que ainda não tem linha usa o custo do cadastro, como a tela mostra)
		lateral := ` JOIN LATERAL (SELECT count(*) FILTER (WHERE il.atual <> 0 OR il.custo_medio IS NOT NULL) n, min(coalesce(il.custo_medio, ` + custoCadastroSQL + `)) mn, max(coalesce(il.custo_medio, ` + custoCadastroSQL + `)) mx
			FROM unnest($1::uuid[]) lj(id) LEFT JOIN item_lojas il ON il.item_id = i.id AND il.loja_id = lj.id) d ON d.n > 0`
		args := []any{lids, br.Normalize(q), q, grupo, db.Contem(br.Normalize(q)), db.Contem(q)}
		if err := tx.QueryRow(ctx, `SELECT count(*)::int, (count(*) FILTER (WHERE d.mx <> d.mn))::int FROM itens i`+lateral+` WHERE`+filtroItens, args...).
			Scan(&out.Resumo.Conferidos, &out.Resumo.ComDiferenca); err != nil {
			return err
		}
		extra := ""
		if fl.SoDiferenca {
			extra = ` AND d.mx <> d.mn`
		}
		if fl.SoDiferenca {
			out.Total = out.Resumo.ComDiferenca
		} else {
			out.Total = out.Resumo.Conferidos
		}
		valores := map[uuid.UUID]decimal.Decimal{}
		vr, err := tx.Query(ctx, `SELECT il.loja_id, coalesce(sum(`+valorEstoqueSQL+`), 0)`+fromValorEstoqueSQL+` WHERE il.loja_id = ANY($1) AND`+filtroItens+` GROUP BY il.loja_id`, args...)
		if err != nil {
			return err
		}
		for vr.Next() {
			var id uuid.UUID
			var v decimal.Decimal
			if err := vr.Scan(&id, &v); err != nil {
				vr.Close()
				return err
			}
			valores[id] = v
		}
		vr.Close()
		if err := vr.Err(); err != nil {
			return err
		}
		for _, l := range lojas {
			out.Resumo.ValorPorLoja = append(out.Resumo.ValorPorLoja, CustoValorLoja{LojaID: l.ID, Nome: l.Nome, Valor: valores[l.ID].StringFixed(2)})
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM custo_historico WHERE origem = 'reavaliacao' AND loja_id = ANY($1) AND created_at >= now() - interval '30 days'`, lids).
			Scan(&out.Resumo.Reavaliacoes30Di); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT i.id, i.codigo, i.nome || coalesce(' · ' || i.variacao, ''), coalesce(u.sigla, ''), coalesce(g.nome, ''), `+custoCadastroSQL+`
			FROM itens i LEFT JOIN unidades u ON u.id = coalesce(i.unidade_id, (SELECT x.unidade_id FROM itens x WHERE x.id = i.pai_id))
			LEFT JOIN grupos_produtos g ON g.id = coalesce(i.grupo_id, (SELECT p.grupo_id FROM itens p WHERE p.id = i.pai_id))`+lateral+` WHERE`+filtroItens+extra+
			` ORDER BY lower(i.nome), i.id`+db.Janela{Page: page, Per: per}.SQL(), args...)
		if err != nil {
			return err
		}
		type linhaCad struct {
			p      CustoProduto
			cadast decimal.Decimal
		}
		var linhas []linhaCad
		for rows.Next() {
			var l linhaCad
			if err := rows.Scan(&l.p.ItemID, &l.p.Codigo, &l.p.Nome, &l.p.Unidade, &l.p.Grupo, &l.cadast); err != nil {
				rows.Close()
				return err
			}
			linhas = append(linhas, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(linhas))
		for i, l := range linhas {
			ids[i] = l.p.ItemID
		}
		type celula struct {
			custo, saldo decimal.Decimal
			proprio      bool
		}
		cels := map[[2]uuid.UUID]celula{}
		cr, err := tx.Query(ctx, `SELECT il.item_id, il.loja_id, coalesce(il.custo_medio, `+custoCadastroSQL+`), il.custo_medio IS NOT NULL, il.atual
			FROM item_lojas il JOIN itens i ON i.id = il.item_id WHERE il.item_id = ANY($1) AND il.loja_id = ANY($2)`, ids, lids)
		if err != nil {
			return err
		}
		for cr.Next() {
			var it, lj uuid.UUID
			var c celula
			if err := cr.Scan(&it, &lj, &c.custo, &c.proprio, &c.saldo); err != nil {
				cr.Close()
				return err
			}
			cels[[2]uuid.UUID{it, lj}] = c
		}
		cr.Close()
		if err := cr.Err(); err != nil {
			return err
		}
		for _, l := range linhas {
			custos := make([]decimal.Decimal, len(lojas))
			for i, lj := range lojas {
				c, existe := cels[[2]uuid.UUID{l.p.ItemID, lj.ID}]
				if !existe {
					c = celula{custo: l.cadast}
				}
				custos[i] = c.custo
				l.p.Lojas = append(l.p.Lojas, CustoNaLoja{LojaID: lj.ID, Custo: c.custo.StringFixed(4), Proprio: c.proprio, Saldo: c.saldo.String(), Valor: c.saldo.Mul(c.custo).StringFixed(2)})
			}
			l.p.DiferencaPct, l.p.Diferente = diferencaPct(custos)
			out.Items = append(out.Items, l.p)
		}
		return anexo.PreencherFotos(ctx, tx, out.Items, func(l *CustoProduto) (uuid.UUID, **uuid.UUID) { return l.ItemID, &l.FotoID })
	})
	return out, err
}

func confereGrupo(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM grupos_produtos WHERE id = $1)`, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return apperr.Invalid(map[string]string{"grupo_id": "Categoria não encontrada."})
	}
	return nil
}

// CustoMudanca é uma linha do histórico de custo.
type CustoMudanca struct {
	ID        uuid.UUID  `json:"id"`
	Quando    time.Time  `json:"quando"`
	LojaID    uuid.UUID  `json:"loja_id"`
	LojaNome  string     `json:"loja_nome"`
	Origem    string     `json:"origem" enum:"inicial,compra,estorno_compra,devolucao_compra,transferencia,devolucao,estorno_venda,reavaliacao"`
	Descricao string     `json:"descricao" doc:"Ex.: Compra nº 912"`
	Antes     string     `json:"antes"`
	Depois    string     `json:"depois"`
	Saldo     string     `json:"saldo" doc:"Saldo da loja no momento"`
	Motivo    string     `json:"motivo,omitempty" required:"false" doc:"Só na reavaliação manual"`
	Por       string     `json:"por" doc:"Quem fez; «Sistema» quando originado de uma movimentação sem usuário"`
	OrigemID  *uuid.UUID `json:"origem_id,omitempty" required:"false"`
	OrigemNum *int64     `json:"origem_numero,omitempty" required:"false"`
}

// CustoPonto é um ponto da curva do custo (degraus).
type CustoPonto struct {
	Em    time.Time `json:"em"`
	Custo string    `json:"custo" sensivel:"custo"`
}

// CustoFichaLoja é o custo atual do produto numa loja.
type CustoFichaLoja struct {
	CustoLojaRef
	CustoNaLoja
}

// FiltroCustoFicha é a ficha do produto.
type FiltroCustoFicha struct {
	LojaID  string `query:"loja_id" doc:"Loja da curva e do histórico; vazio: a loja ativa (ou a primeira que o usuário vê)"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" minimum:"1" maximum:"200"`
}

// CustoFicha é a aba «Custo por loja» da ficha do produto.
type CustoFicha struct {
	ItemID         uuid.UUID        `json:"item_id"`
	Codigo         string           `json:"codigo"`
	Nome           string           `json:"nome"`
	Unidade        string           `json:"unidade"`
	Lojas          []CustoFichaLoja `json:"lojas"`
	LojaID         uuid.UUID        `json:"loja_id" doc:"Loja da curva e do histórico"`
	Curva          []CustoPonto     `json:"curva" doc:"Custo da loja nos últimos 90 dias, em degraus: o custo inicial, cada alteração e o custo atual"`
	Historico      []CustoMudanca   `json:"historico" doc:"Alterações de custo da loja escolhida, da mais recente para a mais antiga"`
	HistoricoTotal int              `json:"historico_total"`
	Page           int              `json:"page"`
	PerPage        int              `json:"per_page"`
	PodeReavaliar  bool             `json:"pode_reavaliar"`
}

// ObterCustoProduto devolve o custo do produto em cada loja, a curva de 90 dias e o histórico da loja escolhida.
func (s *Service) ObterCustoProduto(ctx context.Context, id uuid.UUID, fl FiltroCustoFicha) (CustoFicha, error) {
	if err := exigirVerCusto(ctx); err != nil {
		return CustoFicha{}, err
	}
	jan := db.NovaJanela(fl.Page, fl.PerPage, 20, 0)
	out := CustoFicha{ItemID: id, Lojas: []CustoFichaLoja{}, Curva: []CustoPonto{}, Historico: []CustoMudanca{}, Page: jan.Page, PerPage: jan.Per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var tipo string
		var variacoes bool
		var cadastro decimal.Decimal
		err := tx.QueryRow(ctx, `SELECT i.codigo, i.nome || coalesce(' · ' || i.variacao, ''), coalesce(u.sigla, ''), i.tipo, i.possui_variacoes, i.custo + i.despesas_acessorias + i.outras_despesas
			FROM itens i LEFT JOIN unidades u ON u.id = coalesce(i.unidade_id, (SELECT x.unidade_id FROM itens x WHERE x.id = i.pai_id)) WHERE i.id = $1 AND i.deleted_at IS NULL`, id).
			Scan(&out.Codigo, &out.Nome, &out.Unidade, &tipo, &variacoes, &cadastro)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Produto")
		}
		if err != nil {
			return err
		}
		lojas, err := lojasVisiveis(ctx, tx)
		if err != nil {
			return err
		}
		if tipo != "produto" || len(lojas) == 0 {
			return nil
		}
		type celula struct {
			custo, saldo decimal.Decimal
			proprio      bool
		}
		cels := map[uuid.UUID]celula{}
		cr, err := tx.Query(ctx, `SELECT il.loja_id, coalesce(il.custo_medio, $3::numeric), il.custo_medio IS NOT NULL, il.atual FROM item_lojas il WHERE il.item_id = $1 AND il.loja_id = ANY($2)`, id, idsDe(lojas), cadastro.String())
		if err != nil {
			return err
		}
		for cr.Next() {
			var lj uuid.UUID
			var c celula
			if err := cr.Scan(&lj, &c.custo, &c.proprio, &c.saldo); err != nil {
				cr.Close()
				return err
			}
			cels[lj] = c
		}
		cr.Close()
		if err := cr.Err(); err != nil {
			return err
		}
		for _, l := range lojas {
			c, existe := cels[l.ID]
			if !existe {
				c = celula{custo: cadastro}
			}
			out.Lojas = append(out.Lojas, CustoFichaLoja{CustoLojaRef: l, CustoNaLoja: CustoNaLoja{LojaID: l.ID, Custo: c.custo.StringFixed(4), Proprio: c.proprio, Saldo: c.saldo.String(), Valor: c.saldo.Mul(c.custo).StringFixed(2)}})
		}
		out.LojaID = lojas[0].ID
		f := apperr.Fields{}
		lj, temLoja := db.IDFiltro(f, "loja_id", fl.LojaID, db.TodasAsLojas)
		if err := f.Err(); err != nil {
			return err
		}
		if temLoja {
			if err := perms.RequireLoja(ctx, tx, lj); err != nil {
				return err
			}
			achou := false
			for _, l := range lojas {
				achou = achou || l.ID == lj
			}
			if !achou {
				return apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
			}
			out.LojaID = lj
		}
		out.PodeReavaliar = perms.Has(ctx, permReavaliarCusto) && !acesso.CustoOculto(ctx) && !variacoes
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM custo_historico WHERE item_id = $1 AND loja_id = $2`, id, out.LojaID).Scan(&out.HistoricoTotal); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(3)
		rows, err := tx.Query(ctx, `SELECT h.id, h.created_at, h.loja_id, l.nome, h.origem, coalesce(h.descricao, ''), h.custo_antes, h.custo_depois, coalesce(h.saldo, 0), coalesce(h.motivo, ''), coalesce(h.ator_nome, 'Sistema'), h.origem_id, h.origem_numero
			FROM custo_historico h JOIN lojas l ON l.id = h.loja_id WHERE h.item_id = $1 AND h.loja_id = $2 ORDER BY h.created_at DESC, h.id DESC`+limite,
			append([]any{id, out.LojaID}, argsJ...)...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var m CustoMudanca
			var a *decimal.Decimal
			var d, sd decimal.Decimal
			if err := rows.Scan(&m.ID, &m.Quando, &m.LojaID, &m.LojaNome, &m.Origem, &m.Descricao, &a, &d, &sd, &m.Motivo, &m.Por, &m.OrigemID, &m.OrigemNum); err != nil {
				rows.Close()
				return err
			}
			m.Depois, m.Saldo = d.StringFixed(4), sd.String()
			if a != nil {
				m.Antes = a.StringFixed(4)
			}
			out.Historico = append(out.Historico, m)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		return curvaDe(ctx, tx, id, out.LojaID, out.Lojas, &out)
	})
	return out, err
}

// curvaDe monta os degraus dos últimos 90 dias: o custo no inicial da janela, cada mudança dentro dela e o custo de agora.
func curvaDe(ctx context.Context, tx pgx.Tx, item, loja uuid.UUID, lojas []CustoFichaLoja, out *CustoFicha) error {
	agora := time.Now()
	inicio := agora.AddDate(0, 0, -90)
	var atual decimal.Decimal
	for _, l := range lojas {
		if l.LojaID == loja {
			atual, _ = decimal.NewFromString(l.Custo)
		}
	}
	// custo no inicial da janela: o «depois» da última mudança anterior a ela; sem ela, o «antes» da primeira mudança da janela; sem mudança, o de agora
	var inicial *decimal.Decimal
	var c decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT custo_depois FROM custo_historico WHERE item_id = $1 AND loja_id = $2 AND created_at < $3 ORDER BY created_at DESC, id DESC LIMIT 1`, item, loja, inicio).Scan(&c); err == nil {
		inicial = &c
	} else if err != pgx.ErrNoRows {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT created_at, coalesce(custo_antes, custo_depois), custo_depois FROM custo_historico WHERE item_id = $1 AND loja_id = $2 AND created_at >= $3 ORDER BY created_at, id`, item, loja, inicio)
	if err != nil {
		return err
	}
	defer rows.Close()
	type mud struct {
		em            time.Time
		antes, depois decimal.Decimal
	}
	var ms []mud
	for rows.Next() {
		var m mud
		if err := rows.Scan(&m.em, &m.antes, &m.depois); err != nil {
			return err
		}
		ms = append(ms, m)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if inicial == nil {
		v := atual
		if len(ms) > 0 {
			v = ms[0].antes
		}
		inicial = &v
	}
	out.Curva = append(out.Curva, CustoPonto{Em: inicio, Custo: inicial.StringFixed(4)})
	for _, m := range ms {
		out.Curva = append(out.Curva, CustoPonto{Em: m.em, Custo: m.depois.StringFixed(4)})
	}
	out.Curva = append(out.Curva, CustoPonto{Em: agora, Custo: atual.StringFixed(4)})
	return nil
}

// ReavaliarCustoInput é o corpo de POST /custos-estoque/reavaliacoes.
type ReavaliarCustoInput struct {
	ItemID uuid.UUID `json:"item_id" jsonschema:"id (uuid) do produto ou da variação"`
	LojaID uuid.UUID `json:"loja_id" jsonschema:"Padrão: a loja atual"`
	Custo  string    `json:"custo" doc:"Novo custo médio por unidade de estoque; zero ou mais" jsonschema:"Novo custo médio por unidade de estoque; zero ou mais (vírgula também é aceita; até 4 casas)"`
	Motivo string    `json:"motivo" minLength:"1" maxLength:"300" doc:"Obrigatório: fica no histórico"`
}

// CustoReavaliado é o resultado de uma reavaliação.
type CustoReavaliado struct {
	ItemID        uuid.UUID `json:"item_id"`
	LojaID        uuid.UUID `json:"loja_id"`
	CustoAntes    string    `json:"custo_antes" doc:"Vazio para quem não tem relatorios.custos.ver"`
	CustoDepois   string    `json:"custo_depois"`
	Saldo         string    `json:"saldo" doc:"Vazio para quem não tem relatorios.custos.ver"`
	VariacaoValor string    `json:"variacao_valor" doc:"Variação do valor do estoque da loja: saldo × (depois − antes)"`
}

// ReavaliarCusto muda à mão o custo médio de um produto numa loja, com motivo. Vale daqui para frente: as vendas já feitas
// mantêm o custo que gravaram. Respeita o fechamento de período do estoque.
func (s *Service) ReavaliarCusto(ctx context.Context, in ReavaliarCustoInput) (CustoReavaliado, error) {
	if err := perms.Require(ctx, permReavaliarCusto); err != nil {
		return CustoReavaliado{}, err
	}
	if err := RecusarReavaliacao(ctx); err != nil {
		return CustoReavaliado{}, err
	}
	var out CustoReavaliado
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		out, err = reavaliarNaTx(ctx, tx, in)
		return err
	})
	return out, err
}

// ReavaliarCustosLoteInput é o corpo de POST /custos-estoque/reavaliacoes/lote (LX-14d: «Atualizar custo» em lote).
type ReavaliarCustosLoteInput struct {
	Motivo string                   `json:"motivo" minLength:"1" maxLength:"300" doc:"Obrigatório: vale para todas as linhas e fica no histórico de cada uma" jsonschema:"Obrigatório: vale para todas as linhas e fica no histórico de cada uma"`
	Itens  []ReavaliarCustosLoteLin `json:"itens" minItems:"1" maxItems:"200" jsonschema:"produtos e lojas com o novo custo (1 a 200 linhas)"`
}

// ReavaliarCustosLoteLin é um produto e a loja do lote, com o novo custo.
type ReavaliarCustosLoteLin struct {
	ItemID uuid.UUID `json:"item_id" doc:"Produto a reavaliar"`
	LojaID uuid.UUID `json:"loja_id" doc:"Loja em que o custo é reavaliado"`
	Custo  string    `json:"custo" doc:"Novo custo médio por unidade de estoque; zero ou mais"`
}

// CustosReavaliadosLote é o resultado do lote, na ordem pedida.
type CustosReavaliadosLote struct {
	Itens []CustoReavaliado `json:"itens"`
}

// RecusarReavaliacao barra quem não vê o custo: reavaliar é escrever o custo novo por cima do que a pessoa não lê.
func RecusarReavaliacao(ctx context.Context) error {
	if acesso.CustoOculto(ctx) {
		return acesso.ErrCustoOculto
	}
	return nil
}

// ReavaliarCustosLote reavalia vários produtos de uma vez pelo mesmo caminho da reavaliação individual (histórico, auditoria,
// fechamento de período), tudo ou nada: se uma linha falhar, nenhuma muda.
func (s *Service) ReavaliarCustosLote(ctx context.Context, in ReavaliarCustosLoteInput) (CustosReavaliadosLote, error) {
	if err := perms.Require(ctx, permReavaliarCusto); err != nil {
		return CustosReavaliadosLote{}, err
	}
	if err := RecusarReavaliacao(ctx); err != nil {
		return CustosReavaliadosLote{}, err
	}
	vistos := map[[2]uuid.UUID]int{}
	f := apperr.Fields{}
	for i, l := range in.Itens {
		k := [2]uuid.UUID{l.ItemID, l.LojaID}
		if j, repetido := vistos[k]; repetido {
			f.Add(fmt.Sprintf("itens[%d]", i), fmt.Sprintf("Este produto já está na linha %d para a mesma loja; envie cada produto e loja uma vez só.", j+1))
		}
		vistos[k] = i
	}
	if err := f.Err(); err != nil {
		return CustosReavaliadosLote{}, err
	}
	out := CustosReavaliadosLote{Itens: make([]CustoReavaliado, 0, len(in.Itens))}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		//texto:ok fatia de CustoReavaliado (ROB-33b: não é texto)
		out.Itens = out.Itens[:0]
		for _, l := range in.Itens {
			r, err := reavaliarNaTx(ctx, tx, ReavaliarCustoInput{ItemID: l.ItemID, LojaID: l.LojaID, Custo: l.Custo, Motivo: in.Motivo})
			if err != nil {
				return err
			}
			out.Itens = append(out.Itens, r)
		}
		return nil
	})
	return out, err
}

func reavaliarNaTx(ctx context.Context, tx pgx.Tx, in ReavaliarCustoInput) (CustoReavaliado, error) {
	out := CustoReavaliado{ItemID: in.ItemID, LojaID: in.LojaID}
	novo, err := novoCusto(in.Custo)
	if err != nil {
		return out, err
	}
	motivo := strings.TrimSpace(in.Motivo)
	if err := perms.RequireLoja(ctx, tx, in.LojaID); err != nil {
		return out, err
	}
	f := apperr.Fields{}
	if err := confere(ctx, tx, f, "loja_id", "lojas", in.LojaID); err != nil {
		return out, err
	}
	if err := confere(ctx, tx, f, "item_id", "produtos", in.ItemID); err != nil {
		return out, err
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
		return out, err
	}
	antes, err := movimento.Reavaliar(ctx, tx, in.LojaID, in.ItemID, novo, motivo)
	if err != nil {
		return out, err
	}
	var saldo decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT atual FROM item_lojas WHERE item_id = $1 AND loja_id = $2`, in.ItemID, in.LojaID).Scan(&saldo); err != nil {
		return out, err
	}
	novo = novo.Round(4)
	out.CustoDepois = novo.StringFixed(4)
	if perms.PodeVerCustos(ctx) { // S-08: o custo de antes e o efeito no valor do estoque só saem para quem vê custos (as chaves de API não veem)
		out.CustoAntes, out.Saldo, out.VariacaoValor = antes.StringFixed(4), saldo.String(), saldo.Mul(novo.Sub(antes)).StringFixed(2)
	}
	// o item da trilha de eventos não leva o custo (S-08): a reavaliação tem a própria entidade
	return out, audit.Log(ctx, tx, "custo_loja", in.ItemID, "reavaliado", map[string]any{
		"loja_id": in.LojaID, "custo": map[string]string{"de": antes.StringFixed(4), "para": out.CustoDepois}, "motivo": motivo})
}

// novoCusto lê o custo digitado na reavaliação por num.Texto («1.234,56» ou «1234.56»; DUP-121).
func novoCusto(s string) (decimal.Decimal, error) {
	d, ok := num.Texto(s)
	if !ok {
		return decimal.Zero, apperr.Invalid(map[string]string{"custo": "Informe o novo custo."})
	}
	return d, nil
}
