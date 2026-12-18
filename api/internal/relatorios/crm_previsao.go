package relatorios

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/rotas"
	"nitrous/api/internal/vendas"
)

// CRM-G03: previsão de vendas por mês e por vendedor. Uma só consulta (sqlPrevisao) serve o relatório «crm-previsao»
// (HTTP, MCP gerar_relatorio, CSV/XLSX) e o widget do Painel. Sem tabela nova: a probabilidade vem da etapa (ou da
// própria oportunidade) em crm_oport_etapas/crm_oportunidades, a meta de metas_venda e o realizado de pedidos.
//
// Por mês de fechamento previsto (data «previsao» da oportunidade, em aberto), cada oportunidade entra com
// valor × probabilidade. A categoria vem da probabilidade: compromisso (≥ 80%), melhor cenário (50–79%) e pipeline (< 50%).
// Realizado = vendas do mês (mesma regra das metas: etapa venda, situação que lança financeiro) menos devoluções concluídas.
// Oportunidade sem data prevista ou com data fora dos meses não entra neles: aparece nos cartões do relatório.
// Oportunidade já ligada a um pedido que conta como venda (pedido_id) sai da previsão: o valor já está no «vendido».
//
// Meta: por vendedor, é a soma das metas do vendedor nas lojas (metas_venda.vendedor_id); a vendedor mapeia loja pelas lojas
// dele (funcionario_lojas) no filtro de lojas das oportunidades, e pela loja do pedido/meta no vendido e na meta. Na linha
// «Todos os vendedores» (PorMes, sem filtro de vendedor) a meta de cada loja e mês é a maior entre a meta da loja
// (vendedor_id vazio) e a soma das metas dos vendedores dela, para não contar duas vezes a mesma meta.

const (
	PrevisaoCompromissoMin   = 80
	PrevisaoMelhorCenarioMin = 50
	previsaoMaxMeses         = 12
)

// FiltroPrevisao é o recorte da previsão: os meses vão do mês de De ao mês de Ate (vazios: o mês atual e os 2 seguintes).
type FiltroPrevisao struct {
	FiltroCRM
	PorMes bool // soma todos os vendedores em uma linha por mês
}

// meses completa o período e devolve o primeiro dia do primeiro mês e o último dia do último.
func (f FiltroPrevisao) meses() (FiltroPrevisao, string, string, error) {
	hoje, err := time.Parse("2006-01-02", br.Hoje())
	if err != nil {
		return f, "", "", err
	}
	ini := time.Date(hoje.Year(), hoje.Month(), 1, 0, 0, 0, 0, time.UTC)
	fim := ini.AddDate(0, 3, -1)
	if f.De != "" {
		d, err := time.Parse("2006-01-02", f.De)
		if err != nil {
			return f, "", "", apperr.InvalidMsg("Use o formato AAAA-MM-DD nas datas.")
		}
		ini = time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
		fim = ini.AddDate(0, 3, -1)
	}
	if f.Ate != "" {
		a, err := time.Parse("2006-01-02", f.Ate)
		if err != nil {
			return f, "", "", apperr.InvalidMsg("Use o formato AAAA-MM-DD nas datas.")
		}
		fim = time.Date(a.Year(), a.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	}
	if fim.Before(ini) {
		return f, "", "", apperr.Invalid(map[string]string{"ate": "A data final não pode ser anterior à inicial."})
	}
	if ini.AddDate(0, previsaoMaxMeses, 0).Before(fim) {
		return f, "", "", apperr.Invalid(map[string]string{"ate": "A previsão cobre no máximo 12 meses."})
	}
	f.De, f.Ate = ini.Format("2006-01-02"), fim.Format("2006-01-02")
	return f, f.De, f.Ate, nil
}

// opSemVendaSQL tira da previsão a oportunidade cujo pedido já virou venda (alias o = crm_oportunidades).
const opSemVendaSQL = "NOT EXISTS (SELECT 1 FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.id = o.pedido_id AND " + vendas.CondicaoVendaContaMetaSQL + ")"

// sqlPrevisao monta o WITH que termina em r (uma linha por mês e vendedor, ou por mês se PorMes).
func sqlPrevisao(f FiltroPrevisao) (string, []any) {
	pa := &db.Condicoes{}
	ph := pa.Param
	ini, fim := ph(f.De), ph(f.Ate)
	vend, lojas := "", ""
	if f.Vendedor != nil {
		vend = ph(*f.Vendedor)
	}
	if f.FiltrarLojas {
		lojas = ph(f.Lojas)
	}
	// cond monta o filtro de vendedor e de loja de uma tabela; loja = coluna de loja (vazia: pelas lojas do vendedor)
	cond := func(vendCol, lojaCol string) string {
		s := ""
		if vend != "" {
			s += " AND " + vendCol + " = " + vend
		}
		if lojas != "" {
			if lojaCol != "" {
				s += " AND " + lojaCol + " = ANY(" + lojas + "::uuid[])"
			} else {
				s += " AND EXISTS (SELECT 1 FROM funcionario_lojas fl WHERE fl.funcionario_id = " + vendCol + " AND fl.loja_id = ANY(" + lojas + "::uuid[]))"
			}
		}
		return s
	}
	condLoja := func(lojaCol string) string {
		if lojas == "" {
			return ""
		}
		return " AND " + lojaCol + " = ANY(" + lojas + "::uuid[])"
	}
	tz := tzCRM
	sql := `WITH op AS (
			SELECT date_trunc('month', o.previsao)::date mes, o.vendedor_id, o.valor, o.valor * x.p / 100 pond, x.p
			FROM crm_oportunidades o JOIN crm_oport_etapas e ON e.id = o.etapa_id
			CROSS JOIN LATERAL (SELECT coalesce(o.probabilidade, e.probabilidade) p) x
			WHERE o.deleted_at IS NULL AND e.tipo = 'aberta' AND ` + opSemVendaSQL + ` AND o.previsao BETWEEN ` + ini + `::date AND ` + fim + `::date` + cond("o.vendedor_id", "") + `),
		oa AS (SELECT mes, vendedor_id, count(*)::int qtd, sum(valor) valor, sum(pond) ponderado,
				coalesce(sum(pond) FILTER (WHERE p >= ` + strconv.Itoa(PrevisaoCompromissoMin) + `), 0) compromisso,
				coalesce(sum(pond) FILTER (WHERE p >= ` + strconv.Itoa(PrevisaoMelhorCenarioMin) + ` AND p < ` + strconv.Itoa(PrevisaoCompromissoMin) + `), 0) melhor,
				coalesce(sum(pond) FILTER (WHERE p < ` + strconv.Itoa(PrevisaoMelhorCenarioMin) + `), 0) pipeline
			FROM op GROUP BY mes, vendedor_id),
		mt AS (SELECT m.mes, m.vendedor_id, sum(m.valor) meta FROM metas_venda m
			WHERE m.vendedor_id IS NOT NULL AND m.mes BETWEEN ` + ini + `::date AND ` + fim + `::date` + cond("m.vendedor_id", "m.loja_id") + ` GROUP BY m.mes, m.vendedor_id),
		rz AS (SELECT date_trunc('month', p.data_venda)::date mes, p.vendedor_id, sum(p.total) vendido FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id
			WHERE ` + vendas.CondicaoVendaContaMetaSQL + ` AND p.vendedor_id IS NOT NULL
				AND p.data_venda BETWEEN ` + ini + `::date AND ` + fim + `::date` + cond("p.vendedor_id", "p.loja_id") + ` GROUP BY 1, 2),
		dv AS (SELECT date_trunc('month', (d.created_at AT TIME ZONE '` + tz + `')::date)::date mes, p.vendedor_id, sum(d.valor) devolvido FROM devolucoes d JOIN pedidos p ON p.id = d.pedido_id
			WHERE ` + vendas.CondicaoDevolucaoConcluidaSQL + ` AND p.vendedor_id IS NOT NULL AND (d.created_at AT TIME ZONE '` + tz + `')::date BETWEEN ` + ini + `::date AND ` + fim + `::date` + cond("p.vendedor_id", "p.loja_id") + ` GROUP BY 1, 2),
		chaves AS (SELECT mes, vendedor_id FROM oa UNION SELECT mes, vendedor_id FROM mt UNION SELECT mes, vendedor_id FROM rz UNION SELECT mes, vendedor_id FROM dv),
		base AS (SELECT k.mes, k.vendedor_id, coalesce(oa.qtd, 0) qtd, coalesce(oa.valor, 0) valor, coalesce(oa.ponderado, 0) ponderado,
				coalesce(oa.compromisso, 0) compromisso, coalesce(oa.melhor, 0) melhor, coalesce(oa.pipeline, 0) pipeline,
				coalesce(mt.meta, 0) meta, coalesce(rz.vendido, 0) - coalesce(dv.devolvido, 0) realizado
			FROM chaves k LEFT JOIN oa USING (mes, vendedor_id) LEFT JOIN mt USING (mes, vendedor_id) LEFT JOIN rz USING (mes, vendedor_id) LEFT JOIN dv USING (mes, vendedor_id)),
		`
	if f.PorMes {
		metaTotal := "sum(b.meta)"
		meses := "SELECT mes FROM base"
		mlCTE := ""
		if f.Vendedor == nil {
			// meta da loja (sem vendedor) ou a soma das dos vendedores dela, a maior, por loja e mês
			mlCTE = `ml AS (SELECT mes, sum(greatest(coalesce(loja, 0), coalesce(vend, 0))) meta FROM (
					SELECT m.mes, m.loja_id, sum(m.valor) FILTER (WHERE m.vendedor_id IS NULL) loja, sum(m.valor) FILTER (WHERE m.vendedor_id IS NOT NULL) vend
					FROM metas_venda m WHERE m.mes BETWEEN ` + ini + `::date AND ` + fim + `::date` + condLoja("m.loja_id") + ` GROUP BY m.mes, m.loja_id) x GROUP BY mes),
				`
			metaTotal = "coalesce((SELECT ml.meta FROM ml WHERE ml.mes = k.mes), 0)"
			meses = "SELECT mes FROM base UNION SELECT mes FROM ml"
		}
		sql += mlCTE + `g AS (SELECT k.mes, 'Todos os vendedores' vendedor, coalesce(sum(b.qtd), 0)::int qtd, coalesce(sum(b.valor), 0) valor, coalesce(sum(b.ponderado), 0) ponderado,
				coalesce(sum(b.compromisso), 0) compromisso, coalesce(sum(b.melhor), 0) melhor, coalesce(sum(b.pipeline), 0) pipeline,
				` + metaTotal + ` meta, coalesce(sum(b.realizado), 0) realizado, to_char(k.mes, 'YYYY-MM') id
			FROM (` + meses + `) k LEFT JOIN base b ON b.mes = k.mes GROUP BY k.mes) `
	} else {
		sql += `g AS (SELECT b.mes, fu.nome vendedor, b.qtd, b.valor, b.ponderado, b.compromisso, b.melhor, b.pipeline, b.meta, b.realizado, to_char(b.mes, 'YYYY-MM') || ':' || b.vendedor_id::text id
				FROM base b JOIN funcionarios fu ON fu.id = b.vendedor_id) `
	}
	sql += `, r AS (SELECT id, to_char(mes, 'YYYY-MM') mes, vendedor, qtd, valor::numeric(14,2) valor, compromisso::numeric(14,2) compromisso, melhor::numeric(14,2) melhor_cenario,
				pipeline::numeric(14,2) pipeline, ponderado::numeric(14,2) ponderado, meta::numeric(14,2) meta, realizado::numeric(14,2) realizado,
				(realizado + ponderado)::numeric(14,2) projetado,
				CASE WHEN meta > 0 THEN round(100.0 * (realizado + ponderado) / meta, 1) END pct_meta,
				CASE WHEN meta > 0 THEN round(100.0 * realizado / meta, 1) END pct_realizado FROM g) `
	return sql, pa.Args
}

// LinhaPrevisaoCRM é uma linha da previsão (valores em texto decimal).
type LinhaPrevisaoCRM struct {
	Mes, Vendedor                                          string
	Qtd                                                    int
	Valor, Compromisso, MelhorCenario, Pipeline, Ponderado string
	Meta, Realizado, Projetado                             string
	PctMeta                                                string // projetado ÷ meta, % (vazio sem meta)
}

// ResumoPrevisaoCRM soma o período e conta o que ficou fora dos meses.
type ResumoPrevisaoCRM struct {
	Qtd                                                                        int
	Valor, Compromisso, MelhorCenario, Pipeline, Ponderado                     string
	Meta, Realizado, Projetado, PctMeta                                        string
	SemData, SemDataValor, Vencidas, VencidasValor, Depois, DepoisValor, Antes string // fora dos meses; Vencidas = data antes de hoje (conta também as que estão nos meses)
}

// PrevisaoCRM devolve as linhas (mês × vendedor, ou só por mês) e o resumo, com a regra de visão do filtro.
func PrevisaoCRM(ctx context.Context, tx pgx.Tx, f FiltroPrevisao) ([]LinhaPrevisaoCRM, ResumoPrevisaoCRM, error) {
	var res ResumoPrevisaoCRM
	f, _, _, err := f.meses()
	if err != nil {
		return nil, res, err
	}
	if err := rotas.GarantirEtapas(ctx, tx); err != nil {
		return nil, res, err
	}
	base, args := sqlPrevisao(f)
	rows, err := tx.Query(ctx, base+`SELECT mes, vendedor, qtd, valor::text, compromisso::text, melhor_cenario::text, pipeline::text, ponderado::text, meta::text, realizado::text, projetado::text, coalesce(pct_meta::text, '') FROM r ORDER BY mes, lower(vendedor)`, args...)
	if err != nil {
		return nil, res, err
	}
	defer rows.Close()
	out := []LinhaPrevisaoCRM{}
	soma := map[string]decimal.Decimal{}
	for rows.Next() {
		var l LinhaPrevisaoCRM
		if err := rows.Scan(&l.Mes, &l.Vendedor, &l.Qtd, &l.Valor, &l.Compromisso, &l.MelhorCenario, &l.Pipeline, &l.Ponderado, &l.Meta, &l.Realizado, &l.Projetado, &l.PctMeta); err != nil {
			return nil, res, err
		}
		res.Qtd += l.Qtd
		for k, v := range map[string]string{"valor": l.Valor, "comp": l.Compromisso, "melhor": l.MelhorCenario, "pipe": l.Pipeline, "pond": l.Ponderado, "meta": l.Meta, "real": l.Realizado, "proj": l.Projetado} {
			d, _ := decimal.NewFromString(v)
			soma[k] = soma[k].Add(d)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, res, err
	}
	rows.Close()
	res.Valor, res.Compromisso, res.MelhorCenario, res.Pipeline = soma["valor"].StringFixed(2), soma["comp"].StringFixed(2), soma["melhor"].StringFixed(2), soma["pipe"].StringFixed(2)
	res.Ponderado, res.Meta, res.Realizado, res.Projetado = soma["pond"].StringFixed(2), soma["meta"].StringFixed(2), soma["real"].StringFixed(2), soma["proj"].StringFixed(2)
	if soma["meta"].IsPositive() {
		res.PctMeta = soma["proj"].Mul(decimal.NewFromInt(100)).Div(soma["meta"]).StringFixed(1)
	}
	// fora dos meses: sem data, vencida (antes de hoje), antes do primeiro mês sem estar vencida e depois do último
	b := &db.Condicoes{}
	f.onde(b)
	b.Raw("e.tipo = 'aberta'")
	b.Raw(opSemVendaSQL)
	de, ate, hoje := b.Param(f.De)+"::date", b.Param(f.Ate)+"::date", b.Param(br.Hoje())+"::date"
	err = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE o.previsao IS NULL)::text, coalesce(sum(o.valor) FILTER (WHERE o.previsao IS NULL), 0)::numeric(14,2)::text,
			count(*) FILTER (WHERE o.previsao < `+hoje+`)::text, coalesce(sum(o.valor) FILTER (WHERE o.previsao < `+hoje+`), 0)::numeric(14,2)::text,
			count(*) FILTER (WHERE o.previsao > `+ate+`)::text, coalesce(sum(o.valor) FILTER (WHERE o.previsao > `+ate+`), 0)::numeric(14,2)::text,
			count(*) FILTER (WHERE o.previsao < `+de+` AND o.previsao >= `+hoje+`)::text
		FROM crm_oportunidades o JOIN crm_oport_etapas e ON e.id = o.etapa_id WHERE `+joinE(b.Onde), b.Args...).
		Scan(&res.SemData, &res.SemDataValor, &res.Vencidas, &res.VencidasValor, &res.Depois, &res.DepoisValor, &res.Antes)
	return out, res, err
}

func crmPrevisao() *Def {
	return &Def{Perms: PermsCRMFunil, AceitaLoja: true, LojaPadrao: "todas", Run: rodarCRMPrevisao,
		Info: RelatorioInfo{ID: "crm-previsao", Grupo: GrupoVendas, Titulo: "Previsão de vendas do CRM",
			Descricao:   "Por mês de fechamento previsto e por vendedor: oportunidades em aberto ponderadas pela probabilidade (compromisso, melhor cenário e pipeline), contra a meta e o que já foi vendido (na linha «Todos os vendedores» entram também as metas das lojas, sem vendedor). Oportunidade já ligada a uma venda não conta de novo. Sem período, mostra o mês atual e os 2 seguintes.",
			OrdemPadrao: "mes", AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{{"de", "Mês inicial", TipoData, nil}, {"ate", "Mês final", TipoData, nil}, {"vendedor_id", "Vendedor", TipoPessoa, nil},
				{"agrupar", "Agrupar", TipoEscolha, []RelatorioOpcao{{"vendedor", "Por mês e vendedor"}, {"mes", "Só por mês"}}}}),
			Colunas: colunasDe([]colunaDef{
				{"mes", "Mês", TipoTexto, "mes", true, false}, {"vendedor", "Vendedor", TipoTexto, "lower(vendedor)", true, false}, {"qtd", "Oportunidades", TipoNumero, "qtd", true, false},
				{"valor", "Valor em aberto", TipoDinheiro, "valor", false, false}, {"compromisso", "Compromisso (≥ 80%)", TipoDinheiro, "compromisso", true, false},
				{"melhor_cenario", "Melhor cenário (50–79%)", TipoDinheiro, "melhor_cenario", true, false}, {"pipeline", "Pipeline (< 50%)", TipoDinheiro, "pipeline", true, false},
				{"ponderado", "Valor ponderado", TipoDinheiro, "ponderado", true, false}, {"realizado", "Vendido no mês", TipoDinheiro, "realizado", true, false},
				{"projetado", "Vendido + ponderado", TipoDinheiro, "projetado", true, false}, {"meta", "Meta", TipoDinheiro, "meta", true, false},
				{"pct_meta", "% da meta", TipoNumero, "pct_meta", true, false},
			})}}
}

func rodarCRMPrevisao(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	f, err := escopoRelatorioCRM(ctx, tx, c)
	if err != nil {
		return out, err
	}
	fp, _, _, err := FiltroPrevisao{FiltroCRM: f, PorMes: c.F["agrupar"] == "mes"}.meses()
	if err != nil {
		return out, err
	}
	linhas, res, err := PrevisaoCRM(ctx, tx, fp)
	if err != nil {
		return out, err
	}
	out.Total = len(linhas)
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Meta", Valor: res.Meta, Tipo: "dinheiro"},
		{Rotulo: "Vendido", Valor: res.Realizado, Tipo: "dinheiro", Detalhe: "no período, sem as devoluções"},
		{Rotulo: "Valor ponderado", Valor: res.Ponderado, Tipo: "dinheiro", Detalhe: "compromisso " + res.Compromisso + " · melhor cenário " + res.MelhorCenario + " · pipeline " + res.Pipeline},
		{Rotulo: "Vendido + ponderado", Valor: res.Projetado, Tipo: "dinheiro"},
	}
	if res.PctMeta != "" {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "% da meta", Valor: res.PctMeta + "%", Detalhe: "(vendido + ponderado) ÷ meta", Percentual: res.PctMeta})
	}
	if res.SemData != "0" {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Sem data prevista", Valor: res.SemData, Tipo: "numero", Detalhe: "valor " + res.SemDataValor + " fora da previsão"})
	}
	if res.Vencidas != "0" {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Previsão vencida", Valor: res.Vencidas, Tipo: "numero", Detalhe: "valor " + res.VencidasValor + " com data antes de hoje"})
	}
	if res.Depois != "0" {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Depois do período", Valor: res.Depois, Tipo: "numero", Detalhe: "valor " + res.DepoisValor + " com previsão depois do último mês"})
	}
	if res.Antes != "0" {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Antes do período", Valor: res.Antes, Tipo: "numero", Detalhe: "com previsão antes do primeiro mês"})
	}
	base, args := sqlPrevisao(fp)
	return paginaCRM(ctx, tx, c, base, args, out)
}
