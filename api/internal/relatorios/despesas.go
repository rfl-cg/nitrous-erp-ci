package relatorios

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// Análise de despesas (LX-14e), em Relatórios › Financeiro: Pareto, despesas recorrentes e fora do padrão.
//
// Os três leem os mesmos fatos da DRE (financeiro.Despesas): por caixa (padrão, como a DRE «movimentação»), o principal de
// cada baixa na data da baixa; por competência, o total do lançamento na data de competência. A conta fica em despesas_calc.go
// (sem banco); aqui ficam o catálogo, os filtros e a saída. HTTP, painel e MCP passam pelo mesmo caminho (AnaliseDespesas).

var permsDespesas = []string{"relatorios.financeiro.ver", "financeiro.pagar.ver"}

const (
	RelatorioDespesasParetoID      = "despesas-pareto"
	RelatorioDespesasRecorrentesID = "despesas-recorrentes"
	RelatorioDespesasForaPadraoID  = "despesas-fora-do-padrao"
	// maxMesesDespesas é o período máximo do Pareto e das fora do padrão (o mesmo da DRE).
	maxMesesDespesas = 36
)

var opcoesBaseDespesas = []RelatorioOpcao{{"caixa", "Caixa (data da baixa)"}, {"competencia", "Competência"}}

func filtroBase() filtroDef { return filtroDef{"base", "Base", TipoEscolha, opcoesBaseDespesas} }

func despesasPareto() *Def {
	return &Def{Perms: permsDespesas, AceitaLoja: true, PeriodoMes: true, Run: rodarParetoDespesas,
		Info: RelatorioInfo{ID: RelatorioDespesasParetoID, Grupo: GrupoFinanceiro, Titulo: "Despesas: Pareto", AbreGerado: true, OrdemPadrao: "posicao",
			Descricao: "Onde está o dinheiro que sai: despesas por plano de contas, fornecedor ou centro de custo, do maior para o menor, com a curva de 80/20.",
			Filtros: filtrosDe([]filtroDef{{"de", "Período de", TipoData, nil}, {"ate", "Período até", TipoData, nil},
				{"agrupar", "Agrupar por", TipoEscolha, opcoesAgruparDespesas}, filtroBase()}),
			Colunas: colunasDe([]colunaDef{
				{"posicao", "Posição", TipoNumero, "posicao", true, false}, {"item", "Item", TipoTexto, "item", true, false}, {"valor", "Valor", TipoDinheiro, "valor", true, false},
				{"lancamentos", "Lançamentos", TipoNumero, "lancamentos", true, false}, {"porcentagem", "Porcentagem", TipoNumero, "porcentagem", true, false},
				{"acumulada", "Porcentagem acumulada", TipoNumero, "acumulada", true, false}, {"classe", "Classe", TipoSelo, "classe", true, false},
			})}}
}

func despesasRecorrentes() *Def {
	return &Def{Perms: permsDespesas, AceitaLoja: true, Run: rodarRecorrentesDespesas,
		Info: RelatorioInfo{ID: RelatorioDespesasRecorrentesID, Grupo: GrupoFinanceiro, Titulo: "Despesas recorrentes", AbreGerado: true, OrdemPadrao: "media_mensal", OrdemDesc: true,
			Descricao: "Gastos que se repetem: o mesmo fornecedor, com valor a ±10% de um valor de referência, em ao menos 3 dos últimos 6 meses, com a média mensal e a próxima data esperada. Valor parecido = a ±10% de um valor de referência.",
			Filtros:   filtrosDe([]filtroDef{{"ate", "Referência (últimos 6 meses até)", TipoData, nil}, filtroBase()}),
			Colunas: colunasDe([]colunaDef{
				{"fornecedor", "Fornecedor", TipoTexto, "fornecedor", true, false}, {"plano", "Plano de contas", TipoTexto, "plano", true, false},
				{"media_mensal", "Média mensal", TipoDinheiro, "media_mensal", true, false}, {"ultimo_valor", "Último valor", TipoDinheiro, "ultimo_valor", true, false},
				{"meses", "Meses (de 6)", TipoNumero, "meses", true, false}, {"ultima_data", "Última data", TipoData, "ultima_data", true, false},
				{"proxima_data", "Próxima data esperada", TipoData, "proxima_data", true, false},
			})}}
}

func despesasForaPadrao() *Def {
	return &Def{Perms: permsDespesas, AceitaLoja: true, PeriodoMes: true, Run: rodarForaPadraoDespesas,
		Info: RelatorioInfo{ID: RelatorioDespesasForaPadraoID, Grupo: GrupoFinanceiro, Titulo: "Despesas fora do padrão", AbreGerado: true, OrdemPadrao: "valor", OrdemDesc: true,
			Descricao: "Lançamentos do período acima da média da conta do plano mais 2 desvios-padrão, nos últimos 12 meses (a conta precisa de ao menos 6 lançamentos).",
			Filtros:   filtrosDe([]filtroDef{{"de", "Período de", TipoData, nil}, {"ate", "Período até", TipoData, nil}, filtroBase()}),
			Colunas: colunasDe([]colunaDef{
				{"data", "Data", TipoData, "data", true, false}, {"plano", "Plano de contas", TipoTexto, "plano", true, false}, {"fornecedor", "Fornecedor", TipoTexto, "fornecedor", true, false},
				{"descricao", "Descrição", TipoTexto, "descricao", true, false}, {"valor", "Valor", TipoDinheiro, "valor", true, false}, {"media", "Média da conta", TipoDinheiro, "media", true, false},
				{"desvio", "Desvio-padrão", TipoDinheiro, "desvio", false, false}, {"limite", "Limite (média + 2 desvios)", TipoDinheiro, "limite", true, false}, {"vezes", "Vezes a média", TipoNumero, "vezes", true, false},
			})}}
}

// escopoDespesas é o que as três partes têm em comum: as lojas do usuário e a base (caixa ou competência).
type escopoDespesas struct {
	lojas          []uuid.UUID
	filtrar        bool
	porCompetencia bool
}

func escopoDe(c Consulta) escopoDespesas {
	return escopoDespesas{lojas: c.Lojas, filtrar: c.LojasFiltrar, porCompetencia: c.F["base"] == "competencia"}
}

func (e escopoDespesas) carregar(ctx context.Context, tx pgx.Tx, de, ate time.Time) ([]financeiro.Despesa, error) {
	return financeiro.Despesas(ctx, tx, financeiro.FiltroDespesas{Lojas: e.lojas, FiltrarLojas: e.filtrar, De: de, Ate: ate, PorCompetencia: e.porCompetencia})
}

func dataFiltro(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

// periodoDespesas lê de e ate (já validados como data). Sem de, vale o início do mês de ate; sem ate, vale hoje (ou o fim do
// mês de de, se ele for depois de hoje). O período cobre no máximo 36 meses, como a DRE.
func periodoDespesas(f map[string]string) (de, ate time.Time, err error) {
	hoje := dataFiltro(br.Hoje())
	de, ate = dataFiltro(f["de"]), dataFiltro(f["ate"])
	switch {
	case ate.IsZero() && de.IsZero():
		ate = hoje
	case ate.IsZero():
		if ate = hoje; ate.Before(de) {
			ate = ultimoDiaMes(de)
		}
	}
	if de.IsZero() {
		de = primeiroDiaMes(ate)
	}
	if de.After(ate) {
		return de, ate, apperr.Invalid(map[string]string{"de": "O período inicial não pode ser depois do final."})
	}
	if indiceMesAbs(ate)-indiceMesAbs(de)+1 > maxMesesDespesas {
		return de, ate, apperr.Invalid(map[string]string{"ate": fmt.Sprintf("O período cobre no máximo %d meses.", maxMesesDespesas)})
	}
	return de, ate, nil
}

// referenciaDespesas é o mês de referência das recorrentes: ate, ou hoje.
func referenciaDespesas(f map[string]string) time.Time {
	if t := dataFiltro(f["ate"]); !t.IsZero() {
		return t
	}
	return dataFiltro(br.Hoje())
}

func porDespesas(f map[string]string) string {
	if f["agrupar"] == "" {
		return porPlano
	}
	return f["agrupar"]
}

// carga é o que as três partes usam: as despesas do menor período que cobre todas, lidas uma vez só.
type carga struct{ ds []financeiro.Despesa }

// carregarAnalise lê as despesas uma única vez para o período [de, ate]: cobre o Pareto (de a ate), as recorrentes (6 meses até ate)
// e o padrão (12 meses até ate, e o período, se ele for mais longo).
func (e escopoDespesas) carregarAnalise(ctx context.Context, tx pgx.Tx, de, ate time.Time) (carga, error) {
	ini := primeiroDiaMes(ate).AddDate(0, -(foraPadraoMeses - 1), 0)
	if de.Before(ini) {
		ini = de
	}
	ds, err := e.carregar(ctx, tx, ini, ate)
	return carga{ds}, err
}

// entre devolve as despesas de [de, ate].
func (c carga) entre(de, ate time.Time) []financeiro.Despesa {
	var out []financeiro.Despesa
	for _, d := range c.ds {
		if !d.Data.Before(de) && !d.Data.After(ate) {
			out = append(out, d)
		}
	}
	return out
}

func (c carga) pareto(de, ate time.Time, por string) ([]DespesaParetoLinha, decimal.Decimal, decimal.Decimal) {
	return paretoDespesas(c.entre(de, ate), por)
}

func (c carga) recorrentes(ref time.Time) []DespesaRecorrente { return recorrentesDespesas(c.ds, ref) }

func (c carga) foraPadrao(de, ate time.Time) []DespesaForaPadrao { return foraDoPadrao(c.ds, de, ate) }

// linhasMem ordena (pela coluna da ordem; número, data ou texto, conforme o tipo da coluna) e pagina linhas que já estão na
// memória; o que passar do teto de exportação volta vazio, como nos outros relatórios (o service recusa).
func linhasMem(c Consulta, colunas []RelatorioColuna, linhas []map[string]string) []map[string]string {
	col, tipo := c.OrdemSQL, TipoTexto
	for _, k := range colunas {
		if k.ID == col {
			tipo = k.Tipo
		}
	}
	numerico := tipo == TipoNumero || tipo == TipoDinheiro
	sort.SliceStable(linhas, func(i, j int) bool {
		a, b := linhas[i][col], linhas[j][col]
		var menor, igual bool
		if numerico {
			da, db := decimal.RequireFromString(a), decimal.RequireFromString(b)
			menor, igual = da.LessThan(db), da.Equal(db)
		} else { // data AAAA-MM-DD ordena como texto
			a, b = strings.ToLower(a), strings.ToLower(b)
			menor, igual = a < b, a == b
		}
		if igual {
			return false
		}
		return menor != c.Desc
	})
	if c.Exportar && len(linhas) > c.Limite {
		return nil
	}
	if c.Offset >= len(linhas) {
		return []map[string]string{}
	}
	fim := min(len(linhas), c.Offset+c.Limite)
	return linhas[c.Offset:fim]
}

// notaForaDaCurva avisa quanto ficou de fora do Pareto por estar negativo ou zerado.
func notaForaDaCurva(fora decimal.Decimal) string {
	if fora.IsZero() {
		return ""
	}
	return " · R$ " + br.Moeda(fora.Abs().StringFixed(2)) + " em créditos/estornos fora da curva"
}

func dinheiroCartao(rotulo string, v decimal.Decimal, detalhe string) RelatorioCartao {
	return RelatorioCartao{Rotulo: rotulo, Valor: v.StringFixed(2), Tipo: TipoDinheiro, Detalhe: detalhe}
}

func rodarParetoDespesas(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	de, ate, err := periodoDespesas(c.F)
	if err != nil {
		return out, err
	}
	por := porDespesas(c.F)
	cg, err := escopoDe(c).carregarAnalise(ctx, tx, de, ate)
	if err != nil {
		return out, err
	}
	linhas, total, fora := cg.pareto(de, ate, por)
	out.Total = len(linhas)
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	rotuloPor := slices.IndexFunc(opcoesAgruparDespesas, func(o RelatorioOpcao) bool { return o.Valor == por })
	classes := map[string]struct {
		n     int
		valor decimal.Decimal
	}{}
	for _, l := range linhas {
		k := classes[l.Classe]
		k.n++
		k.valor = k.valor.Add(decimal.RequireFromString(l.Valor))
		classes[l.Classe] = k
	}
	for _, cl := range []string{"A", "B", "C"} {
		k := classes[cl]
		pct := decimal.Zero
		if total.IsPositive() {
			pct = k.valor.Mul(decimal.NewFromInt(100)).Div(total).Round(2)
		}
		ct := dinheiroCartao("Curva "+cl, k.valor, fmt.Sprintf("%d itens · %s%% do valor", k.n, br.Moeda(pct.StringFixed(2))))
		ct.Percentual = pct.StringFixed(2)
		out.Cartoes = append(out.Cartoes, ct)
	}
	out.Cartoes = append(out.Cartoes, dinheiroCartao("Total de despesas", total, fmt.Sprintf("%d itens · por %s%s", len(linhas), strings.ToLower(opcoesAgruparDespesas[rotuloPor].Rotulo), notaForaDaCurva(fora))))
	if !c.Exportar {
		g := &RelatorioGrafico{Pontos: []RelatorioPonto{}, Subtitulo: "Barras com o valor de cada item; a linha mostra o percentual acumulado (80% = os poucos que pesam mais)"}
		for _, l := range linhas[:min(len(linhas), maxPontosGrafico)] {
			g.Pontos = append(g.Pontos, RelatorioPonto{Rotulo: l.Item, Valor: l.Valor, Acumulado: l.Acumulada, Classe: l.Classe})
		}
		g.Titulo = fmt.Sprintf("As %d maiores despesas por %s", len(g.Pontos), strings.ToLower(opcoesAgruparDespesas[rotuloPor].Rotulo))
		if len(g.Pontos) == 1 {
			g.Titulo = "A maior despesa por " + strings.ToLower(opcoesAgruparDespesas[rotuloPor].Rotulo)
		}
		out.Grafico = g
	}
	mapas := make([]map[string]string, len(linhas))
	for i, l := range linhas {
		mapas[i] = map[string]string{"posicao": fmt.Sprint(l.Posicao), "item": l.Item, "valor": l.Valor, "lancamentos": fmt.Sprint(l.Lancamentos), "porcentagem": l.Porcentagem, "acumulada": l.Acumulada, "classe": l.Classe}
	}
	out.Linhas = linhasMem(c, despesasPareto().Info.Colunas, mapas)
	return out, nil
}

func rodarRecorrentesDespesas(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	ref := referenciaDespesas(c.F)
	e := escopoDe(c)
	ds, err := e.carregar(ctx, tx, primeiroDiaMes(ref).AddDate(0, -(recorrenciaJanela-1), 0), ref)
	if err != nil {
		return out, err
	}
	l := recorrentesDespesas(ds, ref)
	out.Total = len(l)
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	soma := decimal.Zero
	mapas := make([]map[string]string, len(l))
	for i, r := range l {
		soma = soma.Add(decimal.RequireFromString(r.MediaMensal))
		mapas[i] = map[string]string{"fornecedor": r.Fornecedor, "plano": r.Plano, "media_mensal": r.MediaMensal, "ultimo_valor": r.UltimoValor, "meses": fmt.Sprint(r.Meses), "ultima_data": r.UltimaData, "proxima_data": r.ProximaData}
	}
	out.Cartoes = []RelatorioCartao{{Rotulo: "Gastos recorrentes", Valor: fmt.Sprint(len(l)), Tipo: TipoNumero, Detalhe: "em ao menos 3 dos últimos 6 meses"},
		dinheiroCartao("Média mensal somada", soma, "o que já está comprometido todo mês")}
	out.Linhas = linhasMem(c, despesasRecorrentes().Info.Colunas, mapas)
	return out, nil
}

func rodarForaPadraoDespesas(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	de, ate, err := periodoDespesas(c.F)
	if err != nil {
		return out, err
	}
	cg, err := escopoDe(c).carregarAnalise(ctx, tx, de, ate)
	if err != nil {
		return out, err
	}
	l := cg.foraPadrao(de, ate)
	out.Total = len(l)
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	soma, excesso := decimal.Zero, decimal.Zero
	mapas := make([]map[string]string, len(l))
	for i, r := range l {
		v, m := decimal.RequireFromString(r.Valor), decimal.RequireFromString(r.Media)
		soma, excesso = soma.Add(v), excesso.Add(v.Sub(m))
		mapas[i] = map[string]string{"data": r.Data, "plano": r.Plano, "fornecedor": r.Fornecedor, "descricao": r.Descricao, "valor": r.Valor, "media": r.Media, "desvio": r.Desvio, "limite": r.Limite, "vezes": r.Vezes}
	}
	out.Cartoes = []RelatorioCartao{{Rotulo: "Fora do padrão", Valor: fmt.Sprint(len(l)), Tipo: TipoNumero, Detalhe: "lançamentos acima da média + 2 desvios"},
		dinheiroCartao("Valor fora do padrão", soma, "soma dos lançamentos marcados"), dinheiroCartao("Acima da média", excesso, "quanto passou da média das contas")}
	out.Linhas = linhasMem(c, despesasForaPadrao().Info.Colunas, mapas)
	return out, nil
}

// AnaliseDespesasPedido é o pedido da análise inteira (MCP): os mesmos filtros dos três relatórios.
type AnaliseDespesasPedido struct {
	LojaID  string
	De, Ate string
	Base    string
	Agrupar string
}

// AnaliseDespesas junta os três relatórios numa resposta só, com o mesmo cálculo e as mesmas regras (permissões, lojas do
// usuário, período, base).
type AnaliseDespesas struct {
	Base         string               `json:"base" enum:"caixa,competencia"`
	Agrupar      string               `json:"agrupar" enum:"plano,fornecedor,centro"`
	De           string               `json:"de"`
	Ate          string               `json:"ate"`
	Total        string               `json:"total" doc:"Despesas do período (Pareto)"`
	ForaDaCurva  string               `json:"fora_da_curva" doc:"Soma dos itens que ficaram negativos ou zerados (estornos, créditos); não entram na curva nem no total"`
	Pareto       []DespesaParetoLinha `json:"pareto"`
	Recorrentes  []DespesaRecorrente  `json:"recorrentes" doc:"Referência: os 6 meses até o mês de «ate»"`
	ForaDoPadrao []DespesaForaPadrao  `json:"fora_do_padrao"`
}

// AnaliseDespesas confere as permissões dos relatórios, resolve as lojas permitidas e roda as três partes sobre o mesmo escopo.
func (s *Service) AnaliseDespesas(ctx context.Context, p AnaliseDespesasPedido) (AnaliseDespesas, error) {
	d := despesasPareto()
	if err := exigir(ctx, d); err != nil {
		return AnaliseDespesas{}, err
	}
	f, err := validarFiltros(d, map[string]string{"loja_id": p.LojaID, "de": p.De, "ate": p.Ate, "base": p.Base, "agrupar": p.Agrupar})
	if err != nil {
		return AnaliseDespesas{}, err
	}
	de, ate, err := periodoDespesas(f)
	if err != nil {
		return AnaliseDespesas{}, err
	}
	out := AnaliseDespesas{Base: "caixa", Agrupar: porDespesas(f), De: de.Format("2006-01-02"), Ate: ate.Format("2006-01-02")}
	if f["base"] == "competencia" {
		out.Base = "competencia"
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, filtrar, err := resolverLojas(ctx, tx, f)
		if err != nil {
			return err
		}
		e := escopoDespesas{lojas: lojas, filtrar: filtrar, porCompetencia: out.Base == "competencia"}
		cg, err := e.carregarAnalise(ctx, tx, de, ate)
		if err != nil {
			return err
		}
		pareto, total, fora := cg.pareto(de, ate, out.Agrupar)
		out.Pareto, out.Total, out.ForaDaCurva = pareto, total.StringFixed(2), fora.StringFixed(2)
		out.Recorrentes = cg.recorrentes(ate)
		out.ForaDoPadrao = cg.foraPadrao(de, ate)
		return nil
	})
	if out.Pareto == nil {
		out.Pareto = []DespesaParetoLinha{}
	}
	if out.Recorrentes == nil {
		out.Recorrentes = []DespesaRecorrente{}
	}
	if out.ForaDoPadrao == nil {
		out.ForaDoPadrao = []DespesaForaPadrao{}
	}
	return out, err
}

// resolverLojas confere a loja do filtro e devolve as lojas permitidas ao usuário (S-04).
func resolverLojas(ctx context.Context, tx pgx.Tx, filtros map[string]string) ([]uuid.UUID, bool, error) {
	if id := filtros["loja_id"]; id != "" && id != "todas" {
		var existe bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM lojas WHERE id=$1)", id).Scan(&existe); err != nil {
			return nil, false, err
		}
		if !existe {
			return nil, false, apperr.Invalid(map[string]string{"loja_id": "Loja inexistente."})
		}
	}
	return perms.FiltroLojas(ctx, tx, filtros["loja_id"])
}

// ResumoDespesas é o que o widget do Painel mostra: os maiores gastos recorrentes e quantos lançamentos do período estão fora do padrão.
type ResumoDespesas struct {
	Recorrentes []DespesaRecorrente
	ForaPadrao  int
}

// ResumoDespesas roda, numa transação já aberta (sob RLS), as recorrentes (6 meses até `ate`) e as fora do padrão de [de, ate],
// lendo as despesas uma vez só. Confere as permissões do relatório; lojas já vêm resolvidas pelo painel.
func (s *Service) ResumoDespesas(ctx context.Context, tx pgx.Tx, de, ate string, lojas []uuid.UUID, filtrar bool, topo int) (ResumoDespesas, error) {
	if err := exigir(ctx, despesasPareto()); err != nil {
		return ResumoDespesas{}, err
	}
	f, err := validarFiltros(despesasPareto(), map[string]string{"de": de, "ate": ate})
	if err != nil {
		return ResumoDespesas{}, err
	}
	d, a, err := periodoDespesas(f)
	if err != nil {
		return ResumoDespesas{}, err
	}
	cg, err := (escopoDespesas{lojas: lojas, filtrar: filtrar}).carregarAnalise(ctx, tx, d, a)
	if err != nil {
		return ResumoDespesas{}, err
	}
	rec := cg.recorrentes(a)
	if topo > 0 && len(rec) > topo {
		rec = rec[:topo]
	}
	return ResumoDespesas{Recorrentes: rec, ForaPadrao: len(cg.foraPadrao(d, a))}, nil
}
