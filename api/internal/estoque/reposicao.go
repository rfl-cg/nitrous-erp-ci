package estoque

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ---------- Reposição: sugestão de compra (OE-12) ----------
// «O que comprar», por loja. Para cada produto que movimenta estoque:
//
//	média diária     = saídas por venda dos últimos N dias (menos estornos e devoluções de venda) ÷ N          (N = dias_media, padrão 30)
//	consumo no prazo = média diária × (prazo do fornecedor + dias de segurança)
//	ponto de pedido  = o maior entre o mínimo do cadastro e o consumo no prazo
//	disponível       = saldo + o que ainda falta chegar de compras abertas (OE-13)
//	precisa repor    = disponível abaixo do ponto de pedido
//	alvo             = o máximo do cadastro (se maior que o ponto de pedido) ou ponto de pedido + consumo no prazo
//	sugestão         = alvo − disponível, arredondada para cima ao múltiplo da embalagem (fator de compra do produto) e nunca
//	                   abaixo da quantidade mínima do fornecedor
//
// Compra aberta (a chegar) entra no disponível, então a sugestão não pede de novo o que já está a caminho, nem o que a
// própria sugestão gerou. O fornecedor é o da última compra do produto (a mais recente em qualquer loja), ou, sem compra,
// o primeiro cadastrado no produto; sem nenhum, a linha fica «sem fornecedor». Prazo, preço e quantidade mínima vêm do
// cadastro do produto no fornecedor (item_fornecedores); faltando, valem o prazo padrão, o custo da última compra e o custo do
// produto. O aviso diário é o evento estoque.abaixo_do_minimo (W-01b); esta lista é para onde ele leva.

const (
	reposDiasMediaPadrao     = 30
	ReposDiasSegurancaPadrao = 3
	reposPrazoPadrao         = 7
)

type FiltroReposicao struct {
	LojaID        string `query:"loja_id" doc:"Padrão: loja atual"`
	FornecedorID  string `query:"fornecedor_id" doc:"Só os produtos deste fornecedor"`
	DiasMedia     int    `query:"dias_media" minimum:"0" maximum:"365" doc:"Janela da média de saída (padrão 30; 0 = padrão)"`
	DiasSeguranca int    `query:"dias_seguranca" minimum:"0" maximum:"365" default:"3" doc:"Folga de dias além do prazo de entrega (padrão 3; 0 = sem folga)"`
	PrazoPadrao   int    `query:"prazo_padrao" minimum:"0" maximum:"365" doc:"Prazo de entrega quando o fornecedor não tem o seu cadastrado (padrão 7)"`
}

type ReposicaoItem struct {
	ItemID           uuid.UUID  `json:"item_id"`
	Codigo           string     `json:"codigo"`
	Nome             string     `json:"nome"`
	Unidade          string     `json:"unidade"`
	Atual            string     `json:"atual" doc:"Saldo na loja"`
	Minimo           string     `json:"minimo"`
	Maximo           string     `json:"maximo"`
	AChegar          string     `json:"a_chegar" doc:"Quantidade pendente de recebimento em compras abertas, em unidades de estoque (OE-13)"`
	Disponivel       string     `json:"disponivel" doc:"Saldo mais a quantidade a receber"`
	MediaDiaria      string     `json:"media_diaria" doc:"Saída média por dia na janela"`
	PontoPedido      string     `json:"ponto_pedido"`
	Alvo             string     `json:"alvo"`
	Sugerida         string     `json:"sugerida" doc:"Quantidade sugerida em unidades de estoque"`
	Multiplo         string     `json:"multiplo" doc:"Embalagem de compra (fator do produto): a sugestão é múltipla dela"`
	CustoUnit        string     `json:"custo_unit" doc:"Custo estimado por unidade de estoque (preço do fornecedor, última compra ou custo do produto)" sensivel:"custo"`
	Valor            string     `json:"valor" doc:"Sugerida × custo estimado"`
	FornecedorMotivo string     `json:"fornecedor_motivo,omitempty" required:"false" doc:"FOR-01: por que este fornecedor (melhor preço vigente, líquido de desconto, que atende a quantidade; o padrão desempata). Vazio quando nenhum fornecedor tem preço vigente"`
	Motivo           string     `json:"motivo" enum:"abaixo_do_minimo,previsao" doc:"abaixo_do_minimo: o disponível ficou abaixo do mínimo; previsao: o consumo no prazo excede o saldo disponível"`
	DiasCobertura    *string    `json:"dias_cobertura" doc:"Quantos dias o disponível dura na média; vazio sem saída no período"`
	FotoID           *uuid.UUID `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
}

type ReposicaoGrupo struct {
	FornecedorID   *uuid.UUID      `json:"fornecedor_id"`
	FornecedorNome string          `json:"fornecedor_nome" doc:"Vazio no grupo «sem fornecedor»"`
	PrazoDias      int             `json:"prazo_dias" doc:"Prazo de entrega usado no grupo (o maior dos itens)"`
	Itens          []ReposicaoItem `json:"itens"`
	Total          string          `json:"total"`
}

type Reposicao struct {
	LojaID        uuid.UUID        `json:"loja_id"`
	LojaNome      string           `json:"loja_nome"`
	DiasMedia     int              `json:"dias_media"`
	DiasSeguranca int              `json:"dias_seguranca"`
	PrazoPadrao   int              `json:"prazo_padrao"`
	Grupos        []ReposicaoGrupo `json:"grupos"`
	TotalItens    int              `json:"total_itens"`
	Total         string           `json:"total"`
}

// reposEntrada é o que a conta precisa de um produto (tudo em unidades de estoque).
type reposEntrada struct {
	atual, minimo, maximo, aChegar, vendido decimal.Decimal
	fatorCompra, qtdMinimaForn              decimal.Decimal
	prazo                                   int
}

type reposCalc struct {
	media, ponto, alvo, disponivel, sugerida decimal.Decimal
	precisa                                  bool
	motivo                                   string
	cobertura                                *decimal.Decimal
}

// calcularSugestao é a fórmula da reposição, sem banco (ver o comentário do arquivo).
func calcularSugestao(e reposEntrada, diasMedia, diasSeg int) reposCalc {
	var r reposCalc
	vendido := decimal.Max(e.vendido, decimal.Zero)
	if diasMedia > 0 {
		r.media = vendido.Div(decimal.NewFromInt(int64(diasMedia)))
	}
	consumo := r.media.Mul(decimal.NewFromInt(int64(e.prazo + diasSeg)))
	r.ponto = decimal.Max(e.minimo, consumo)
	r.disponivel = e.atual.Add(e.aChegar)
	if r.media.IsPositive() {
		c := r.disponivel.Div(r.media)
		r.cobertura = &c
	}
	if !r.ponto.IsPositive() || !r.disponivel.LessThan(r.ponto) {
		return r
	}
	r.alvo = e.maximo
	if !e.maximo.GreaterThan(r.ponto) {
		r.alvo = r.ponto.Add(consumo)
	}
	qtd := r.alvo.Sub(r.disponivel)
	if !qtd.IsPositive() {
		return r
	}
	if e.qtdMinimaForn.GreaterThan(qtd) { // o mínimo do fornecedor vem antes do múltiplo da embalagem: o resultado continua múltiplo
		qtd = e.qtdMinimaForn
	}
	if e.fatorCompra.GreaterThan(decimal.NewFromInt(1)) {
		qtd = qtd.Div(e.fatorCompra).Ceil().Mul(e.fatorCompra)
	}
	qtd = qtd.RoundCeil(3)
	r.sugerida, r.precisa = qtd, true
	r.motivo = "previsao"
	if e.minimo.IsPositive() && r.disponivel.LessThan(e.minimo) {
		r.motivo = "abaixo_do_minimo"
	}
	return r
}

type linhaRepos struct {
	item       ReposicaoItem
	fornecedor *uuid.UUID
	fornNome   string
	prazo      int
	sugerida   decimal.Decimal
	custo      decimal.Decimal
}

// paramsRepos são os parâmetros já com os padrões aplicados.
type paramsRepos struct{ diasMedia, diasSeg, prazoPadrao int }

// reposDiasMax é o teto dos três parâmetros em dias, o mesmo do GET da sugestão (minimum 0, maximum 365). A validação mora aqui,
// no service, para que HTTP e MCP recusem igual: segurança negativa encolheria o horizonte (prazo + folga) e a sugestão compraria
// a menos, sem erro (ROB-124); média ou prazo sem teto viravam uma data absurda na janela das vendas (SEG-50).
const reposDiasMax = 365

// normalizarRepos confere a faixa e aplica os padrões. Na média e no prazo, 0 pede o padrão; na segurança o padrão é o nil, porque
// 0 quer dizer «sem folga».
func normalizarRepos(diasMedia int, diasSeg *int, prazoPadrao int) (paramsRepos, error) {
	p := paramsRepos{diasMedia: diasMedia, diasSeg: ReposDiasSegurancaPadrao, prazoPadrao: prazoPadrao}
	f := apperr.Fields{}
	confereDias := func(campo string, n int, msg string) {
		if n < 0 || n > reposDiasMax {
			f.Add(campo, msg)
		}
	}
	confereDias("dias_media", diasMedia, "Informe de 0 a 365 dias para a média de saída.")
	confereDias("prazo_padrao", prazoPadrao, "Informe de 0 a 365 dias de prazo de entrega.")
	if diasSeg != nil {
		confereDias("dias_seguranca", *diasSeg, "Informe de 0 a 365 dias de segurança.")
		p.diasSeg = *diasSeg
	}
	if err := f.Err(); err != nil {
		return paramsRepos{}, err
	}
	if p.diasMedia == 0 {
		p.diasMedia = reposDiasMediaPadrao
	}
	if p.prazoPadrao == 0 {
		p.prazoPadrao = reposPrazoPadrao
	}
	return p, nil
}

var reposSQL = `
WITH vend AS (
  SELECT item_id, sum(CASE WHEN tipo = 'saida' AND origem = 'venda' THEN quantidade
                           WHEN tipo = 'entrada' AND origem IN ('estorno_venda','devolucao') THEN -quantidade ELSE 0 END) AS liquido
  FROM estoque_movimentos WHERE loja_id = $1 AND created_at >= $2 GROUP BY item_id
), chegar AS (
  SELECT x.item_id, sum((x.quantidade - x.qtd_recebida) * x.fator) AS qtd` + aChegarFrom + `
  WHERE c.loja_id = $1 AND` + aChegarWhere + ` GROUP BY x.item_id
), ult AS (
  SELECT DISTINCT ON (x.item_id) x.item_id,
         (x.subtotal * (1 - CASE WHEN c.total_itens > 0 THEN LEAST(1, (CASE WHEN c.desconto_tipo = 'percentual' THEN round(c.total_itens * c.desconto / 100, 2) ELSE c.desconto END) / c.total_itens) ELSE 0 END)
          + x.rateio) / NULLIF(x.quantidade * x.fator, 0) AS custo
  FROM compra_itens x JOIN compras c ON c.id = x.compra_id JOIN situacoes_compra s ON s.id = c.situacao_id
  WHERE c.deleted_at IS NULL AND c.tipo = 'produto' AND s.exibir_listagem AND x.tipo = 'produto'
  ORDER BY x.item_id, c.data_emissao DESC, c.created_at DESC
)
SELECT i.id, i.codigo, i.nome || coalesce(' · ' || i.variacao, ''), coalesce(u.sigla, ''), i.fator_compra, i.custo,
       il.atual, il.minimo, il.maximo, coalesce(v.liquido, 0), coalesce(ch.qtd, 0),
       pn.id, coalesce(pn.razao_social, pn.nome, ''), f.prazo_dias, f.qtd_minima, CASE WHEN ` + itens.SQLPrecoVigente("f") + ` THEN ` + itens.SQLPrecoLiquido("f") + ` END, ult.custo
FROM item_lojas il
JOIN itens i ON i.id = il.item_id
LEFT JOIN unidades u ON u.id = coalesce(i.unidade_id, (SELECT y.unidade_id FROM itens y WHERE y.id = i.pai_id))
LEFT JOIN vend v ON v.item_id = i.id
LEFT JOIN chegar ch ON ch.item_id = i.id
LEFT JOIN ult ON ult.item_id = i.id
LEFT JOIN unnest($3::uuid[], $4::uuid[]) AS pd(item_id, fornecedor_id) ON pd.item_id = i.id
LEFT JOIN pessoas pn ON pn.id = pd.fornecedor_id
LEFT JOIN item_fornecedores f ON f.item_id = i.id AND f.fornecedor_id = pn.id
WHERE il.loja_id = $1 AND i.deleted_at IS NULL AND i.ativo AND i.tipo = 'produto' AND i.movimenta_estoque
  AND NOT i.possui_variacoes AND NOT i.possui_composicao
  AND (il.minimo > 0 OR il.maximo > 0 OR coalesce(v.liquido, 0) > 0)
ORDER BY i.nome, i.codigo`

// reposicaoDaLoja calcula as linhas sugeridas de uma loja (já com a loja conferida), em ordem de nome.
func reposicaoDaLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID, p paramsRepos, forn *uuid.UUID) ([]linhaRepos, error) {
	desde := time.Now().AddDate(0, 0, -p.diasMedia)
	// FOR-01: preços de fornecedor que valem hoje, de todos os produtos da loja, numa consulta só
	var ids []uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT coalesce(array_agg(item_id), '{}') FROM item_lojas WHERE loja_id = $1`, loja).Scan(&ids); err != nil {
		return nil, err
	}
	vigentes, err := itens.PrecosVigentes(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	// o fornecedor padrão de cada produto vem da regra única de itens.FornecedoresPadrao (última compra, ou o primeiro por nome)
	padroes, err := itens.FornecedoresPadrao(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	comPadrao, fornPadrao := make([]uuid.UUID, 0, len(padroes)), make([]uuid.UUID, 0, len(padroes))
	for item, forn := range padroes {
		comPadrao, fornPadrao = append(comPadrao, item), append(fornPadrao, forn)
	}
	rows, err := tx.Query(ctx, reposSQL, loja, desde, comPadrao, fornPadrao)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []linhaRepos
	for rows.Next() {
		var l linhaRepos
		var fatorCompra, custoItem, atual, minimo, maximo, vendido, aChegar decimal.Decimal
		var fid *uuid.UUID
		var prazo *int
		var qtdMin, preco, custoUlt *decimal.Decimal
		var nome, codigo, unid string
		var itemID uuid.UUID
		if err := rows.Scan(&itemID, &codigo, &nome, &unid, &fatorCompra, &custoItem, &atual, &minimo, &maximo, &vendido, &aChegar,
			&fid, &l.fornNome, &prazo, &qtdMin, &preco, &custoUlt); err != nil {
			return nil, err
		}
		e := reposEntrada{atual: atual, minimo: minimo, maximo: maximo, aChegar: aChegar, vendido: vendido, fatorCompra: fatorCompra, prazo: p.prazoPadrao}
		if prazo != nil {
			e.prazo = *prazo
		}
		if qtdMin != nil {
			e.qtdMinimaForn = *qtdMin
		}
		r := calcularSugestao(e, p.diasMedia, p.diasSeg)
		if !r.precisa {
			continue
		}
		// FOR-01: o fornecedor de melhor preço vigente (menor líquido que atende a quantidade; empate fica no padrão)
		var motivoForn string
		if m := itens.MelhorPreco(vigentes[itemID], r.sugerida, fid); m != nil {
			motivoForn = "Melhor preço vigente: R$ " + br.Virgula(num.S2(m.Liquido)) + " em " + m.Nome
			if fid == nil || m.FornecedorID != *fid {
				if fid != nil && l.fornNome != "" {
					motivoForn += " (padrão: " + l.fornNome + ")"
				}
				e2 := e
				e2.prazo, e2.qtdMinimaForn = p.prazoPadrao, m.QtdMinima
				if m.PrazoDias != nil {
					e2.prazo = *m.PrazoDias
				}
				if r2 := calcularSugestao(e2, p.diasMedia, p.diasSeg); r2.precisa {
					e, r, fid, l.fornNome, preco = e2, r2, &m.FornecedorID, m.Nome, &m.Liquido
				}
			} else {
				preco = &m.Liquido
			}
		}
		if forn != nil && (fid == nil || *fid != *forn) {
			continue
		}
		custo := custoItem
		switch {
		case preco != nil:
			custo = *preco
		case custoUlt != nil:
			custo = custoUlt.Round(4)
		}
		l.fornecedor, l.prazo, l.sugerida, l.custo = fid, e.prazo, r.sugerida, custo
		l.item = ReposicaoItem{ItemID: itemID, Codigo: codigo, Nome: nome, Unidade: unid, Atual: atual.String(), Minimo: minimo.String(), Maximo: maximo.String(),
			AChegar: aChegar.String(), Disponivel: r.disponivel.String(), MediaDiaria: r.media.Round(3).String(), PontoPedido: r.ponto.Round(3).String(), Alvo: r.alvo.Round(3).String(),
			FornecedorMotivo: motivoForn, Sugerida: r.sugerida.String(), Multiplo: fatorCompra.String(), CustoUnit: custo.StringFixed(2), Valor: num.S2(r.sugerida.Mul(custo)), Motivo: r.motivo}
		if r.cobertura != nil {
			c := r.cobertura.Round(1).String()
			l.item.DiasCobertura = &c
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SugestaoReposicao é a lista «o que comprar» da loja, agrupada por fornecedor.
func (s *Service) SugestaoReposicao(ctx context.Context, fl FiltroReposicao) (Reposicao, error) {
	if err := perms.Require(ctx, "estoque.compras.ver"); err != nil {
		return Reposicao{}, err
	}
	pr, err := normalizarRepos(fl.DiasMedia, &fl.DiasSeguranca, fl.PrazoPadrao)
	if err != nil {
		return Reposicao{}, err
	}
	var out Reposicao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		var forn *uuid.UUID
		if fl.FornecedorID != "" {
			id, err := uuid.Parse(fl.FornecedorID)
			if err != nil {
				return apperr.Invalid(map[string]string{"fornecedor_id": "Fornecedor inválido."})
			}
			forn = &id
		}
		linhas, err := reposicaoDaLoja(ctx, tx, loja, pr, forn)
		if err != nil {
			return err
		}
		out = Reposicao{LojaID: loja, DiasMedia: pr.diasMedia, DiasSeguranca: pr.diasSeg, PrazoPadrao: pr.prazoPadrao, Grupos: []ReposicaoGrupo{}, TotalItens: len(linhas)}
		nome, achou, err := db.NomeDe(ctx, tx, "lojas", loja)
		if err == nil && !achou {
			err = pgx.ErrNoRows
		}
		if err != nil {
			return err
		}
		out.LojaNome = nome
		out.Grupos, out.Total = agruparReposicao(linhas)
		for i := range out.Grupos {
			if err := anexo.PreencherFotos(ctx, tx, out.Grupos[i].Itens, func(l *ReposicaoItem) (uuid.UUID, **uuid.UUID) { return l.ItemID, &l.FotoID }); err != nil {
				return err
			}
		}
		return nil
	})
	ocultarCustosReposicao(ctx, &out)
	if err == nil {
		err = s.db.Tx(ctx, func(tx pgx.Tx) error { return ocultarReposicaoCega(ctx, tx, &out) })
	}
	return out, err
}

// ocultarReposicaoCega (YT-10): loja com conferência cega: o que falta chegar das compras abertas (e o que dele se deduz: disponível,
// custo estimado, valor e totais) fica escondido de quem não é da gerência. A quantidade sugerida não muda.
func ocultarReposicaoCega(ctx context.Context, tx pgx.Tx, r *Reposicao) error {
	if perms.Has(ctx, permGerenciaCega) {
		return nil
	}
	cfg, err := lerConfig(ctx, tx)
	if err != nil || !cfg.cegaNaLoja(r.LojaID) {
		return err
	}
	r.Total = ""
	for g := range r.Grupos {
		r.Grupos[g].Total = ""
		for i := range r.Grupos[g].Itens {
			it := &r.Grupos[g].Itens[i]
			it.AChegar, it.Disponivel, it.CustoUnit, it.Valor, it.FornecedorMotivo = "", "", "", "", ""
		}
	}
	return nil
}

// ocultarCustosReposicao tira o custo estimado, o valor das linhas e os totais de quem não tem relatorios.custos.ver (S-08):
// sem fornecedor nem compra anterior a estimativa é o custo do cadastro do produto, e o total o revelaria. A quantidade
// sugerida não muda e a compra gerada segue usando o custo estimado (valor gravado).
func ocultarCustosReposicao(ctx context.Context, r *Reposicao) {
	if perms.PodeVerCustos(ctx) {
		return
	}
	r.Total = ""
	for g := range r.Grupos {
		r.Grupos[g].Total = ""
		for i := range r.Grupos[g].Itens {
			r.Grupos[g].Itens[i].CustoUnit, r.Grupos[g].Itens[i].Valor, r.Grupos[g].Itens[i].FornecedorMotivo = "", "", ""
		}
	}
}

// agruparReposicao agrupa por fornecedor (por nome; «sem fornecedor» por último) e soma os valores.
func agruparReposicao(linhas []linhaRepos) ([]ReposicaoGrupo, string) {
	idx := map[uuid.UUID]int{}
	grupos := []ReposicaoGrupo{}
	semForn := -1
	totais := []decimal.Decimal{}
	for _, l := range linhas {
		var g int
		if l.fornecedor == nil {
			if semForn < 0 {
				grupos = append(grupos, ReposicaoGrupo{Itens: []ReposicaoItem{}})
				totais = append(totais, decimal.Zero)
				semForn = len(grupos) - 1
			}
			g = semForn
		} else if i, ok := idx[*l.fornecedor]; ok {
			g = i
		} else {
			grupos = append(grupos, ReposicaoGrupo{FornecedorID: l.fornecedor, FornecedorNome: l.fornNome, Itens: []ReposicaoItem{}})
			totais = append(totais, decimal.Zero)
			g = len(grupos) - 1
			idx[*l.fornecedor] = g
		}
		grupos[g].Itens = append(grupos[g].Itens, l.item)
		if l.prazo > grupos[g].PrazoDias {
			grupos[g].PrazoDias = l.prazo
		}
		v, _ := decimal.NewFromString(l.item.Valor)
		totais[g] = totais[g].Add(v)
	}
	total := decimal.Zero
	for i := range grupos {
		grupos[i].Total = num.S2(totais[i])
		total = total.Add(totais[i])
	}
	sort.SliceStable(grupos, func(a, b int) bool {
		if (grupos[a].FornecedorID == nil) != (grupos[b].FornecedorID == nil) {
			return grupos[a].FornecedorID != nil
		}
		return strings.ToLower(grupos[a].FornecedorNome) < strings.ToLower(grupos[b].FornecedorNome)
	})
	return grupos, num.S2(total)
}

// ---------- Gerar as compras ----------

type ReposicaoEscolha struct {
	ItemID       uuid.UUID  `json:"item_id" jsonschema:"id (uuid) do produto a repor"`
	FornecedorID *uuid.UUID `json:"fornecedor_id,omitempty" required:"false" doc:"Padrão: o fornecedor sugerido; informe para alterar (obrigatório se a linha está «sem fornecedor»)"`
	Quantidade   string     `json:"quantidade,omitempty" required:"false" doc:"Padrão: a quantidade sugerida (em unidades de estoque)"`
}

type GerarComprasReposicaoInput struct {
	LojaID        string             `json:"loja_id,omitempty" required:"false" doc:"Padrão: loja atual"`
	DiasMedia     int                `json:"dias_media,omitempty" required:"false" minimum:"0" maximum:"365" doc:"Os mesmos parâmetros da sugestão (0 = padrão)"`
	DiasSeguranca *int               `json:"dias_seguranca,omitempty" required:"false" minimum:"0" maximum:"365" jsonschema:"dias de estoque de segurança somados à média de saída"`
	PrazoPadrao   int                `json:"prazo_padrao,omitempty" required:"false" minimum:"0" maximum:"365" jsonschema:"prazo de entrega padrão, em dias"`
	SituacaoID    *uuid.UUID         `json:"situacao_id,omitempty" required:"false" doc:"Situação das compras geradas; precisa ser uma que não lance estoque nem financeiro (rascunho). Padrão: a primeira assim"`
	Itens         []ReposicaoEscolha `json:"itens,omitempty" required:"false" maxItems:"1000" doc:"Produtos a pedir. Vazio: todos os sugeridos que têm fornecedor"`
}

type CompraDaReposicao struct {
	ID             uuid.UUID `json:"id"`
	Numero         int64     `json:"numero"`
	FornecedorID   uuid.UUID `json:"fornecedor_id"`
	FornecedorNome string    `json:"fornecedor_nome"`
	Itens          int       `json:"itens"`
	Total          string    `json:"total"`
}

type ComprasDaReposicao struct {
	Compras   []CompraDaReposicao `json:"compras"`
	Situacao  string              `json:"situacao"`
	Ignorados []string            `json:"ignorados" doc:"Produtos sugeridos não incluídos por falta de fornecedor (informe fornecedor_id)"`
}

// GerarComprasReposicao cria uma compra em rascunho por fornecedor com o que a sugestão pede, pelo mesmo caminho da compra
// lançada à mão (gravarCompra): numeração, fechamento, histórico e eventos são os de sempre. As compras nascem numa situação
// que não lança estoque nem financeiro; a sugestão seguinte já as conta como «a chegar».
func (s *Service) GerarComprasReposicao(ctx context.Context, in GerarComprasReposicaoInput) (_ ComprasDaReposicao, falha error) {
	defer func() { falha = acesso.SemQuantias(ctx, falha) }()
	if err := perms.Require(ctx, "estoque.compras.criar"); err != nil {
		return ComprasDaReposicao{}, err
	}
	pr, err := normalizarRepos(in.DiasMedia, in.DiasSeguranca, in.PrazoPadrao)
	if err != nil {
		return ComprasDaReposicao{}, err
	}
	out := ComprasDaReposicao{Compras: []CompraDaReposicao{}, Ignorados: []string{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, in.LojaID)
		if err != nil {
			return err
		}
		situacao, sitNome, err := situacaoRascunho(ctx, tx, in.SituacaoID)
		if err != nil {
			return err
		}
		out.Situacao = sitNome
		// duas gerações ao mesmo tempo para a loja criariam rascunhos repetidos: a segunda espera e já enxerga o que a primeira pediu
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text || ':reposicao:' || $1::text, 0))`, loja); err != nil {
			return err
		}
		linhas, err := reposicaoDaLoja(ctx, tx, loja, pr, nil)
		if err != nil {
			return err
		}
		sugestao := map[uuid.UUID]linhaRepos{}
		for _, l := range linhas {
			sugestao[l.item.ItemID] = l
		}
		type pedido struct {
			item   uuid.UUID
			nome   string
			qtd    decimal.Decimal
			custo  decimal.Decimal
			forn   uuid.UUID
			fornNm string
		}
		var pedidos []pedido
		f := apperr.Fields{}
		if len(in.Itens) == 0 {
			for _, l := range linhas {
				if l.fornecedor == nil {
					out.Ignorados = append(out.Ignorados, l.item.Nome)
					continue
				}
				pedidos = append(pedidos, pedido{item: l.item.ItemID, nome: l.item.Nome, qtd: l.sugerida, custo: l.custo, forn: *l.fornecedor, fornNm: l.fornNome})
			}
		}
		vistos := map[uuid.UUID]bool{}
		for i, e := range in.Itens {
			campo := fmt.Sprintf("itens.%d.", i)
			l, ok := sugestao[e.ItemID]
			if !ok {
				f.Add(campo+"item_id", "Este produto não está na sugestão de reposição desta loja.")
				continue
			}
			if vistos[e.ItemID] {
				f.Add(campo+"item_id", "Este produto foi informado duas vezes.")
				continue
			}
			vistos[e.ItemID] = true
			ped := pedido{item: e.ItemID, nome: l.item.Nome, qtd: l.sugerida, custo: l.custo}
			if e.Quantidade != "" {
				q, ok := num.DecQuantidadePositiva(f, campo+"quantidade", e.Quantidade)
				if !ok {
					continue
				}
				ped.qtd = q
			}
			switch {
			case e.FornecedorID != nil:
				ped.forn = *e.FornecedorID
				if l.fornecedor == nil || *l.fornecedor != ped.forn { // outro fornecedor: o preço da sugestão não vale
					var preco *decimal.Decimal
					if err := tx.QueryRow(ctx, `SELECT CASE WHEN `+itens.SQLPrecoVigente("f")+` THEN `+itens.SQLPrecoLiquido("f")+` END FROM item_fornecedores f WHERE f.item_id = $1 AND f.fornecedor_id = $2`, e.ItemID, ped.forn).Scan(&preco); err != nil && err != pgx.ErrNoRows {
						return err
					}
					if preco != nil {
						ped.custo = *preco
					}
				}
			case l.fornecedor != nil:
				ped.forn = *l.fornecedor
			default:
				f.Add(campo+"fornecedor_id", fmt.Sprintf("%s não tem fornecedor: informe o fornecedor.", l.item.Nome))
				continue
			}
			pedidos = append(pedidos, ped)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if len(pedidos) == 0 {
			return apperr.Conflict("Não há itens a comprar: a sugestão está vazia (ou os produtos não têm fornecedor).")
		}
		// uma compra por fornecedor, na loja da sugestão
		porForn := map[uuid.UUID][]pedido{}
		ordem := []uuid.UUID{}
		for _, ped := range pedidos {
			if _, ok := porForn[ped.forn]; !ok {
				ordem = append(ordem, ped.forn)
			}
			porForn[ped.forn] = append(porForn[ped.forn], ped)
		}
		pr := authctx.Atual(ctx)
		pr.LojaID = loja
		cl := authctx.With(ctx, pr)
		for _, fid := range ordem {
			itens := make([]CompraItemInput, 0, len(porForn[fid]))
			for _, ped := range porForn[fid] {
				itens = append(itens, CompraItemInput{ItemID: ped.item, Quantidade: ped.qtd.String(), CustoUnit: ped.custo.String()})
			}
			sit := situacao
			compra, err := s.gravarCompra(cl, tx, "produto", uuid.Nil, CompraInput{FornecedorID: fid, DataEmissao: br.Hoje(), SituacaoID: &sit, Itens: itens,
				ObservacoesInternas: "Gerada pela sugestão de reposição.", ConfirmarEmEspera: true}) // COM-02: bloqueado recusa; em espera vale a escolha de quem gerou
			if err != nil {
				return err
			}
			out.Compras = append(out.Compras, CompraDaReposicao{ID: compra.ID, Numero: compra.Numero, FornecedorID: fid, FornecedorNome: compra.FornecedorNome, Itens: len(itens), Total: compra.Total})
			if err := audit.Log(cl, tx, "compra", compra.ID, "gerada_reposicao", map[string]any{"itens": len(itens)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return ComprasDaReposicao{}, err
	}
	if !perms.PodeVerCustos(ctx) { // o total de uma compra de um item só revela o custo estimado (S-08)
		for i := range out.Compras {
			out.Compras[i].Total = ""
		}
	}
	return out, nil
}

// situacaoRascunho escolhe a situação das compras geradas: a pedida (que não pode lançar estoque nem financeiro) ou a primeira
// da lista que não lança nada.
func situacaoRascunho(ctx context.Context, tx pgx.Tx, pedida *uuid.UUID) (uuid.UUID, string, error) {
	var id uuid.UUID
	var nome, lanca string
	var visivel bool
	var err error
	if pedida != nil {
		err = tx.QueryRow(ctx, `SELECT id, nome, lancamento, exibir_listagem FROM situacoes_compra WHERE id = $1`, *pedida).Scan(&id, &nome, &lanca, &visivel)
		if err == pgx.ErrNoRows {
			return id, "", apperr.Invalid(map[string]string{"situacao_id": "Situação não encontrada."})
		}
	} else {
		err = tx.QueryRow(ctx, `SELECT id, nome, lancamento, exibir_listagem FROM situacoes_compra WHERE lancamento = 'nao' AND exibir_listagem ORDER BY ordem, nome LIMIT 1`).Scan(&id, &nome, &lanca, &visivel)
		if err == pgx.ErrNoRows {
			return id, "", apperr.Invalid(map[string]string{"situacao_id": "Não há situação de compra que não lance estoque nem financeiro: cadastre uma (ex.: «Em aberto») ou informe a situação."})
		}
	}
	if err != nil {
		return id, "", err
	}
	if lanca != "nao" || !visivel {
		return id, "", apperr.Invalid(map[string]string{"situacao_id": fmt.Sprintf("A situação %s lança estoque ou financeiro (ou está oculta): use uma de rascunho, como «Em aberto».", nome)})
	}
	return id, nome, nil
}
