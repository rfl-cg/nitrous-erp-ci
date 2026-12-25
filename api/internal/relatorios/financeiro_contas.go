package relatorios

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"strings"
)

func filtrosContas() []RelatorioFiltro {
	var out []RelatorioFiltro
	for _, f := range filtrosFinanceiro(finExtrato) {
		if f.ID != "detalhado" && f.ID != "saldo_anterior" {
			out = append(out, f)
		}
	}
	return out
}
func planoContasRelatorio() *Def {
	return &Def{Perms: []string{"relatorios.financeiro.ver", "financeiro.pagar.ver", "financeiro.receber.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarFinanceiro(finPlano), Info: RelatorioInfo{ID: "plano-de-contas", Grupo: GrupoFinanceiro, Titulo: "Plano de contas", Descricao: "Receitas e despesas por classificação do plano de contas.", AbreGerado: true, OrdemPadrao: "classificacao", Filtros: filtrosContas(), Colunas: colunasDe([]colunaDef{
		{"classificacao", "Classificação", TipoTexto, "string_to_array(classificacao,'.')::int[]", true, false}, {"plano", "Plano de contas", TipoTexto, "plano", true, false}, {"quantidade", "Qtd lançamentos", TipoNumero, "quantidade", true, false}, {"valor", "Valor", TipoDinheiro, "valor", true, false}})}}
}
func centrosRelatorio() *Def {
	return &Def{Perms: []string{"relatorios.financeiro.ver", "financeiro.pagar.ver", "financeiro.receber.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarFinanceiro(finCentro), Info: RelatorioInfo{ID: "centros-de-custo", Grupo: GrupoFinanceiro, Titulo: "Centros de custo", Descricao: "Lançamentos e rateios por centro de custo.", AbreGerado: true, OrdemPadrao: "data", Filtros: filtrosContas(), Colunas: colunasDe([]colunaDef{
		{"codigo", "Código", TipoNumero, "codigo", true, false}, {"entidade", "Destinado à", TipoTexto, "entidade", true, false}, {"descricao", "Descrição", TipoTexto, "descricao", true, false}, {"centro", "Categoria", TipoTexto, "centro", true, false}, {"data", "Data", TipoData, "data", true, false}, {"valor", "Valor", TipoDinheiro, "valor", true, false}, {"situacao", "Situação", TipoSelo, "situacao", true, false}})}}
}
func agregarContas(ctx context.Context, tx pgx.Tx, c Consulta, base string, args []any, modo modoFin) (Saida, error) {
	var out Saida
	// O filtro do rateio seleciona só a parcela correspondente, sem repetir o valor integral.
	where := "true"
	ca := db.NovasCondicoes().ComArgs(args...)
	for _, f := range []struct{ id, col string }{{"plano_conta_id", "plano_id"}, {"centro_custo_id", "centro_id"}} {
		if v := c.F[f.id]; v != "" {
			p := ca.Param(v)
			if f.id == "plano_conta_id" {
				where += " AND (classificacao=(SELECT codigo FROM plano_contas WHERE id=" + p + "::uuid) OR classificacao LIKE (SELECT codigo FROM plano_contas WHERE id=" + p + "::uuid)||'.%')"
			} else {
				where += " AND " + f.col + "=" + p + "::uuid"
			}
		}
	}
	args = ca.Args
	base += ", parcelas AS (SELECT * FROM v WHERE " + where + ") "
	source := "SELECT * FROM parcelas WHERE centro_id IS NOT NULL"
	if modo == finPlano {
		source = `SELECT EXISTS(SELECT 1 FROM plano_contas filho WHERE filho.parent_id=pc.id) tem_filhos,pc.codigo classificacao,repeat('  ',pc.nivel-1)||pc.nome plano,count(DISTINCT v.id)::int quantidade,coalesce(sum(v.valor),0)::numeric(18,2) valor FROM plano_contas pc LEFT JOIN parcelas v ON v.classificacao=pc.codigo OR v.classificacao LIKE pc.codigo||'.%' GROUP BY pc.id`
		var receitas, despesas decimal.Decimal
		var n int
		if err := tx.QueryRow(ctx, base+`SELECT coalesce(sum(valor) FILTER(WHERE tipo='receber'),0),coalesce(sum(valor) FILTER(WHERE tipo='pagar'),0),count(DISTINCT plano_id)::int FROM parcelas`, args...).Scan(&receitas, &despesas, &n); err != nil {
			return out, err
		}
		out.Cartoes = []RelatorioCartao{{Rotulo: "Receitas", Valor: receitas.StringFixed(2), Tipo: TipoDinheiro, Detalhe: "total de entradas"}, {Rotulo: "Despesas", Valor: despesas.StringFixed(2), Tipo: TipoDinheiro, Detalhe: "total de saídas"}, {Rotulo: "Saldo líquido", Valor: receitas.Add(despesas).StringFixed(2), Tipo: TipoDinheiro, Detalhe: "receitas − despesas"}, {Rotulo: "Contas movimentadas", Valor: fmt.Sprint(n), Tipo: TipoNumero, Detalhe: "com lançamentos no período"}}
	}
	base += ", resultado AS (" + source + ") "
	if err := tx.QueryRow(ctx, base+"SELECT count(*)::int FROM resultado", args...).Scan(&out.Total); err != nil {
		return out, err
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	dir := c.Direcao()
	var err error
	desempate := ",classificacao"
	if modo == finCentro {
		desempate = ",id,rateio_ordem"
	}
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros; desempate é um de dois literais
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(resultado) FROM resultado ORDER BY %s %s%s%s", c.OrdemSQL, dir, desempate, c.SQLJanela()), args)
	return out, err
}
func bancosRelatorio() *Def {
	return &Def{Perms: []string{"relatorios.financeiro.ver", "financeiro.auxiliares.ver"}, AceitaLoja: true, Run: rodarBancos, Info: RelatorioInfo{ID: "contas-bancarias", Grupo: GrupoFinanceiro, Titulo: "Contas bancárias", Descricao: "Saldo por conta bancária até o dia escolhido.", AbreGerado: true, OrdemPadrao: "conta", Filtros: filtrosDe([]filtroDef{{"conta_bancaria_id", "Conta bancária", TipoTexto, nil}, {"ate", "Até o dia", TipoData, nil}}), Colunas: colunasDe([]colunaDef{{"conta", "Conta bancária", TipoTexto, "conta", true, false}, {"saldo", "Saldo", TipoDinheiro, "saldo", true, false}})}}
}
func rodarBancos(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	ate := c.F["ate"]
	if ate == "" {
		ate = br.Hoje()
	}
	dt, ok := br.DataISO(ate)
	if !ok {
		return out, apperr.Invalid(map[string]string{"ate": "Informe uma data v\u00e1lida."})
	}
	b := &db.Condicoes{}
	b.Raw("cb.ativo")
	if c.LojasFiltrar {
		b.Add("EXISTS(SELECT 1 FROM conta_bancaria_lojas cl WHERE cl.conta_id=cb.id AND cl.loja_id=ANY(?::uuid[]))", c.Lojas)
	}
	if v := c.F["conta_bancaria_id"]; v != "" {
		if err := confereTexto(ctx, tx, v, "conta_bancaria_id"); err != nil {
			return out, err
		}
		b.Add("cb.id=?::uuid", v)
	}

	dataArg := b.Param(dt.AddDate(0, 0, 1))
	lojasSQL := ""
	if c.LojasFiltrar {
		lojasSQL = " AND l.loja_id=ANY(" + b.Param(c.Lojas) + "::uuid[])"
	}
	base := `WITH movimentos AS (SELECT b.conta_id,sum(` + financeiro.EfeitoBaixaSQL + `) valor FROM lancamento_baixas b JOIN lancamentos l ON l.id=b.lancamento_id WHERE b.estornada_em IS NULL AND NOT b.sem_caixa AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND b.data<` + dataArg + lojasSQL + ` GROUP BY b.conta_id), resultado AS (SELECT cb.id,coalesce(nullif(cb.nome,''),'Conta bancária') conta,(cb.saldo_inicial+coalesce(m.valor,0))::numeric(18,2) saldo FROM contas_bancarias cb LEFT JOIN movimentos m ON m.conta_id=cb.id WHERE ` + strings.Join(b.Onde, " AND ") + `) `
	if err := tx.QueryRow(ctx, base+"SELECT count(*) FROM resultado", b.Args...).Scan(&out.Total); err != nil {
		return out, err
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	dir := c.Direcao()
	var err error
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(resultado) FROM resultado ORDER BY %s %s,id%s", c.OrdemSQL, dir, c.SQLJanela()), b.Args)
	return out, err
}
