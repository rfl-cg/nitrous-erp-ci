package relatorios

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// FIN-08: «Orçado × realizado». O orçado e o realizado vêm de financeiro.OrcamentosDoAno, o mesmo que a tela do orçamento e o
// MCP usam; o realizado é o do motor da DRE por competência. Uma linha por orçamento (categoria e loja ou geral): o mês
// escolhido e o acumulado de janeiro até ele, com a variação (orçado menos realizado) e o percentual usado.
func orcadoRealizado() *Def {
	d := &Def{Perms: []string{"relatorios.financeiro.ver", "financeiro.orcamento.ver"}, Run: rodarOrcadoRealizado,
		Info: RelatorioInfo{ID: "orcado-realizado", Grupo: GrupoFinanceiro, Titulo: "Orçado e realizado", Descricao: "Orçamento de despesas por categoria: orçado, realizado, variação e % usado no mês e no acumulado do ano.", OrdemPadrao: "categoria", AbreGerado: true}}
	meses := make([]RelatorioOpcao, 12)
	for i := range meses {
		meses[i] = RelatorioOpcao{strconv.Itoa(i + 1), fmt.Sprintf("%02d", i+1)}
	}
	d.Info.Filtros = filtrosDe([]filtroDef{{"ano", "Ano", TipoTexto, nil}, {"mes", "Mês", TipoEscolha, meses}, {"loja", "Loja (geral ou id da loja)", TipoTexto, nil}})
	d.Info.Colunas = colunasDe([]colunaDef{
		{"categoria", "Categoria", TipoTexto, "categoria", true, false}, {"loja", "Loja", TipoTexto, "loja", true, false}, {"acao", "Ao exceder", TipoSelo, "acao", false, false},
		{"orcado_mes", "Orçado no mês", TipoDinheiro, "orcado_mes", true, false}, {"realizado_mes", "Realizado no mês", TipoDinheiro, "realizado_mes", true, false},
		{"variacao_mes", "Variação no mês", TipoDinheiro, "variacao_mes", true, false}, {"pct_mes", "% usado no mês", TipoNumero, "pct_mes", true, false},
		{"orcado_acum", "Orçado acumulado", TipoDinheiro, "orcado_acum", true, false}, {"realizado_acum", "Realizado acumulado", TipoDinheiro, "realizado_acum", true, false},
		{"variacao_acum", "Variação acumulada", TipoDinheiro, "variacao_acum", true, false}, {"pct_acum", "% usado acumulado", TipoNumero, "pct_acum", true, false}})
	return d
}

var nomeAcaoOrcamento = map[string]string{"mostrar": "Apenas exibir", "avisar": "Avisar", "parar": "Parar"}

func reais(c int64) string { return decimal.New(c, -2).StringFixed(2) }

func pctUsado(real, orc int64) string {
	if orc <= 0 {
		return "0.00"
	}
	return decimal.NewFromInt(real).Mul(decimal.NewFromInt(100)).Div(decimal.NewFromInt(orc)).StringFixed(2)
}

func mustAtoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func rodarOrcadoRealizado(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	hoje := br.Hoje()
	anoHoje := mustAtoi(hoje[:4])
	ano, mes := anoHoje, 12
	if v := c.F["ano"]; v != "" {
		a, err := strconv.Atoi(v)
		if err != nil || a < 2000 || a > 2100 {
			return out, apperr.Invalid(map[string]string{"ano": "Informe um ano entre 2000 e 2100."})
		}
		ano = a
	}
	if ano == anoHoje {
		mes = mustAtoi(hoje[5:7])
	}
	if v := c.F["mes"]; v != "" {
		m, err := strconv.Atoi(v)
		if err != nil || m < 1 || m > 12 {
			return out, apperr.Invalid(map[string]string{"mes": "Informe um mês de 1 a 12."})
		}
		mes = m
	}
	lista, err := financeiro.OrcamentosDoAno(ctx, tx, ano, c.F["loja"])
	if err != nil {
		return out, err
	}
	var linhas []map[string]string
	var tOrcM, tRealM, tOrcA, tRealA int64
	for _, o := range lista.Itens {
		oM, rM := o.MesesCentavos[mes-1], o.RealizadoCentavos[mes-1]
		var oA, rA int64
		for i := 0; i < mes; i++ {
			oA += o.MesesCentavos[i]
			rA += o.RealizadoCentavos[i]
		}
		tOrcM, tRealM, tOrcA, tRealA = tOrcM+oM, tRealM+rM, tOrcA+oA, tRealA+rA
		loja := "Todas as lojas"
		if o.LojaNome != "" {
			loja = o.LojaNome
		}
		linhas = append(linhas, map[string]string{"categoria": o.CategoriaCodigo + " " + o.CategoriaNome, "loja": loja, "acao": nomeAcaoOrcamento[o.Acao],
			"orcado_mes": reais(oM), "realizado_mes": reais(rM), "variacao_mes": reais(oM - rM), "pct_mes": pctUsado(rM, oM),
			"orcado_acum": reais(oA), "realizado_acum": reais(rA), "variacao_acum": reais(oA - rA), "pct_acum": pctUsado(rA, oA)})
	}
	out.Total = len(linhas)
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Orçado no mês", Valor: reais(tOrcM), Tipo: "dinheiro", Detalhe: fmt.Sprintf("%02d/%d", mes, ano)},
		{Rotulo: "Realizado no mês", Valor: reais(tRealM), Tipo: "dinheiro", Detalhe: pctUsado(tRealM, tOrcM) + "% do orçado"},
		{Rotulo: "Orçado acumulado", Valor: reais(tOrcA), Tipo: "dinheiro", Detalhe: fmt.Sprintf("janeiro a %02d/%d", mes, ano)},
		{Rotulo: "Realizado acumulado", Valor: reais(tRealA), Tipo: "dinheiro", Detalhe: pctUsado(tRealA, tOrcA) + "% do orçado"},
	}
	chave := c.OrdemSQL // aqui a «expressão» de cada coluna é o próprio id: a ordenação é feita nas linhas
	sort.SliceStable(linhas, func(i, j int) bool {
		a, b := linhas[i][chave], linhas[j][chave]
		fa, oka := num.Texto(a)
		fb, okb := num.Texto(b)
		if oka && okb {
			return fa.LessThan(fb) != c.Desc && !fa.Equal(fb)
		}
		return (a < b) != c.Desc && a != b
	})
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	ini, fim := min(c.Offset, len(linhas)), min(c.Offset+c.Limite, len(linhas))
	out.Linhas = linhas[ini:fim]
	return out, nil
}
