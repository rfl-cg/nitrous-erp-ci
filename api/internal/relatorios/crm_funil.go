package relatorios

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/rotas"
)

// CRM-G09: relatórios do funil de oportunidades do CRM de campo (conversão e tempo por etapa, ganhos e perdas com motivo,
// pipeline por etapa e por vendedor). As consultas moram aqui e o Painel (widgets do CRM) chama as mesmas funções exportadas.
//
// O histórico de etapas vem de crm_oport_historico (uma linha por passagem, gravada na criação e em cada «mover»).
//
// Loja: a oportunidade não tem loja própria; vale a do vendedor (funcionario_lojas). Vendedor em mais de uma loja entra no
// filtro de cada uma delas, e vendedor sem loja só aparece em «todas» (para quem não é restrito por loja).

const tzCRM = "America/Sao_Paulo"

// PermsCRMFunil: a leitura é a dos relatórios de vendas mais o acesso ao CRM de campo (o vendedor comum só vê o que é dele).
var PermsCRMFunil = []string{"relatorios.vendas.ver", "rotas.visitar|rotas.ver|rotas.editar"}

// FiltroCRM é o recorte comum das consultas do funil. Vendedor nil = todos; FiltrarLojas liga o filtro de lojas (as lojas em
// que o vendedor da oportunidade trabalha).
type FiltroCRM struct {
	De, Ate      string // AAAA-MM-DD
	Vendedor     *uuid.UUID
	Lojas        []uuid.UUID
	FiltrarLojas bool
}

func (f FiltroCRM) onde(b *db.Condicoes) {
	b.Raw("o.deleted_at IS NULL")
	if f.Vendedor != nil {
		b.Add("o.vendedor_id = ?", *f.Vendedor)
	}
	if f.FiltrarLojas {
		b.Add("EXISTS (SELECT 1 FROM funcionario_lojas fl WHERE fl.funcionario_id = o.vendedor_id AND fl.loja_id = ANY(?::uuid[]))", f.Lojas)
	}
}

// periodo completa o período vazio (do dia 1 do mês até hoje) e confere a ordem.
func (f FiltroCRM) periodo() (FiltroCRM, error) {
	hoje := br.Hoje()
	if f.De == "" {
		f.De = hoje[:8] + "01"
	}
	if f.Ate == "" {
		f.Ate = hoje
	}
	d, okData1 := br.DataISO(f.De)
	a, okData2 := br.DataISO(f.Ate)
	if !okData1 || !okData2 {
		return f, apperr.InvalidMsg("Use o formato AAAA-MM-DD nas datas.")
	}
	if d.After(a) {
		return f, apperr.Invalid(map[string]string{"ate": "A data final não pode ser anterior à inicial."})
	}
	return f, nil
}

// Anterior devolve o período de mesma duração que termina no dia antes de De.
func (f FiltroCRM) Anterior() FiltroCRM {
	d, _ := br.DataISO(f.De)
	a, _ := br.DataISO(f.Ate)
	dias := int(a.Sub(d).Hours()/24) + 1
	f.Ate = d.AddDate(0, 0, -1).Format("2006-01-02")
	f.De = d.AddDate(0, 0, -dias).Format("2006-01-02")
	return f
}

// escopoRelatorioCRM aplica as regras de visão do relatório: o vendedor comum é limitado a si mesmo, quem vê tudo pode
// filtrar um vendedor; as lojas seguem o filtro da empresa (S-04).
func escopoRelatorioCRM(ctx context.Context, tx pgx.Tx, c Consulta) (FiltroCRM, error) {
	f := FiltroCRM{De: c.F["de"], Ate: c.F["ate"], Lojas: c.Lojas, FiltrarLojas: c.LojasFiltrar}
	own, err := rotas.EscopoVendedorCRM(ctx, tx)
	if err != nil {
		return f, err
	}
	f.Vendedor = own
	if v := c.F["vendedor_id"]; v != "" && own == nil {
		id, err := uuid.Parse(v)
		if err != nil {
			return f, apperr.Invalid(map[string]string{"vendedor_id": "Id inválido."})
		}
		if err := confere(ctx, tx, id, "vendedor_id"); err != nil {
			return f, err
		}
		f.Vendedor = &id
	}
	return f, nil
}

// ---------- Funil: conversão e tempo por etapa ----------

type EtapaFunilCRM struct {
	ID, Nome, Tipo string
	Entraram       int    // oportunidades criadas no período que passaram pela etapa
	PctTotal       string // % das criadas
	PctAnterior    string // % da etapa aberta anterior (vazio na primeira e nas de fechamento)
	TempoMedioDias string // permanência média (só etapas abertas)
	AgoraQtd       int
	AgoraValor     string
}

type ResumoFunilCRM struct {
	Criadas, Ganhas, Perdidas, EmAberto int
	TaxaGanho                           string // ganhas ÷ (ganhas + perdidas), % (vazio sem fechamentos)
	CicloMedioDias                      string // da criação ao ganho
	ValorGanho                          string
}

const ordemEtapaSQL = `CASE e.tipo WHEN 'aberta' THEN 0 WHEN 'ganha' THEN 1 ELSE 2 END, e.ordem, e.nome`

// criadasNoPeriodo é o WHERE das oportunidades criadas no período.
func (f FiltroCRM) criadas(b *db.Condicoes) {
	f.onde(b)
	b.Add("(o.created_at AT TIME ZONE '"+tzCRM+"')::date >= ?::date", f.De)
	b.Add("(o.created_at AT TIME ZONE '"+tzCRM+"')::date <= ?::date", f.Ate)
}

// sqlFunil monta o WITH que termina em r (uma linha por etapa), sobre as oportunidades criadas no período, lendo o histórico
// de etapas (crm_oport_historico). Uma etapa aberta conta como «passada» quando a oportunidade chegou a ela ou a uma etapa
// posterior (etapa pulada também conta); ganho e perdido contam quem fechou assim. O tempo é a permanência média por
// oportunidade: soma as passagens de cada uma na etapa e tira a média entre as oportunidades.
func sqlFunil(f FiltroCRM) (string, []any) {
	b := &db.Condicoes{}
	f.criadas(b)
	return `WITH o AS (SELECT o.id, o.valor, o.etapa_id FROM crm_oportunidades o WHERE ` + joinE(b.Onde) + `),
		seg AS (SELECT h.oportunidade_id oid, h.etapa_id, e.tipo, e.ordem, h.entrou_em ini, h.saiu_em fim
			FROM crm_oport_historico h JOIN o ON o.id = h.oportunidade_id JOIN crm_oport_etapas e ON e.id = h.etapa_id),
		rk AS (SELECT oid, max(CASE tipo WHEN 'aberta' THEN ordem WHEN 'ganha' THEN 100000 ELSE -1 END) mx, bool_or(tipo = 'ganha') g, bool_or(tipo = 'perdida') p FROM seg GROUP BY oid),
		por_oport AS (SELECT oid, etapa_id, sum(extract(epoch FROM coalesce(fim, now()) - ini) / 86400) dias FROM seg WHERE tipo = 'aberta' GROUP BY oid, etapa_id),
		tempo AS (SELECT etapa_id, avg(dias) dias FROM por_oport GROUP BY etapa_id),
		agora AS (SELECT etapa_id, count(*)::int n, sum(valor) v FROM o GROUP BY etapa_id),
		tot AS (SELECT count(*)::int n FROM o),
		base AS (SELECT e.id::text id, e.nome, e.tipo, t.dias tempo, coalesce(g.n, 0) agora_qtd, coalesce(g.v, 0) agora_valor,
				CASE e.tipo WHEN 'aberta' THEN (SELECT count(*) FROM rk WHERE rk.mx >= e.ordem) WHEN 'ganha' THEN (SELECT count(*) FROM rk WHERE rk.g) ELSE (SELECT count(*) FROM rk WHERE rk.p) END::int entraram,
				row_number() OVER (ORDER BY ` + ordemEtapaSQL + `) pos
			FROM crm_oport_etapas e LEFT JOIN tempo t ON t.etapa_id = e.id LEFT JOIN agora g ON g.etapa_id = e.id
			WHERE e.ativa OR g.n > 0 OR EXISTS (SELECT 1 FROM seg WHERE seg.etapa_id = e.id)),
		r AS (SELECT id, nome etapa, tipo, entraram, pos,
				coalesce(round(100.0 * entraram / nullif((SELECT n FROM tot), 0), 1)::text, '') pct_total,
				CASE WHEN tipo = 'aberta' THEN coalesce(round(100.0 * entraram / nullif(lag(entraram) OVER (PARTITION BY (tipo = 'aberta') ORDER BY pos), 0), 1)::text, '') ELSE '' END pct_anterior,
				CASE WHEN tipo = 'aberta' AND tempo IS NOT NULL THEN round(tempo::numeric, 1)::text ELSE '' END tempo_dias,
				agora_qtd, agora_valor::numeric(14,2) agora_valor, count(*) OVER () total_linhas FROM base) `, b.Args
}

// FunilCRM devolve as etapas e o resumo das oportunidades criadas no período.
func FunilCRM(ctx context.Context, tx pgx.Tx, f FiltroCRM) ([]EtapaFunilCRM, ResumoFunilCRM, error) {
	var res ResumoFunilCRM
	f, err := f.periodo()
	if err != nil {
		return nil, res, err
	}
	if err := rotas.GarantirEtapas(ctx, tx); err != nil {
		return nil, res, err
	}
	base, args := sqlFunil(f)
	rows, err := tx.Query(ctx, base+`SELECT id, etapa, tipo, entraram, pct_total, pct_anterior, tempo_dias, agora_qtd, agora_valor::text FROM r ORDER BY pos`, args...)
	if err != nil {
		return nil, res, err
	}
	defer rows.Close()
	out := []EtapaFunilCRM{}
	for rows.Next() {
		var e EtapaFunilCRM
		if err := rows.Scan(&e.ID, &e.Nome, &e.Tipo, &e.Entraram, &e.PctTotal, &e.PctAnterior, &e.TempoMedioDias, &e.AgoraQtd, &e.AgoraValor); err != nil {
			return nil, res, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, res, err
	}
	rows.Close()
	res, err = resumoFunil(ctx, tx, f)
	return out, res, err
}

// resumoFunil soma os cartões do funil (criadas, ganhas, perdidas, em aberto, taxa e ciclo) do período já completo.
func resumoFunil(ctx context.Context, tx pgx.Tx, f FiltroCRM) (ResumoFunilCRM, error) {
	var res ResumoFunilCRM
	b := &db.Condicoes{}
	f.criadas(b)
	var ciclo *decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT count(*)::int, count(*) FILTER (WHERE e.tipo = 'ganha')::int, count(*) FILTER (WHERE e.tipo = 'perdida')::int, count(*) FILTER (WHERE e.tipo = 'aberta')::int,
			coalesce(sum(o.valor) FILTER (WHERE e.tipo = 'ganha'), 0)::numeric(14,2)::text,
			round((avg(extract(epoch FROM o.ganha_em - o.created_at) / 86400) FILTER (WHERE e.tipo = 'ganha' AND o.ganha_em IS NOT NULL))::numeric, 1)
		FROM crm_oportunidades o JOIN crm_oport_etapas e ON e.id = o.etapa_id WHERE `+joinE(b.Onde), b.Args...).
		Scan(&res.Criadas, &res.Ganhas, &res.Perdidas, &res.EmAberto, &res.ValorGanho, &ciclo)
	if err != nil {
		return res, err
	}
	res.TaxaGanho = taxaGanho(res.Ganhas, res.Perdidas)
	if ciclo != nil {
		res.CicloMedioDias = ciclo.StringFixed(1)
	}
	return res, nil
}

func taxaGanho(g, p int) string {
	if g+p == 0 {
		return ""
	}
	return decimal.NewFromInt(int64(g * 100)).Div(decimal.NewFromInt(int64(g + p))).StringFixed(1)
}

// ---------- Ganhos e perdas ----------

type LinhaGanhoPerdaCRM struct {
	Resultado string // ganha ou perdida
	Motivo    string
	Qtd       int
	Valor     string
	Pct       string // % da quantidade dentro do resultado
}

type ResumoGanhoPerdaCRM struct {
	Ganhas, Perdidas         int
	ValorGanho, ValorPerdido string
	TaxaGanho                string
}

func (f FiltroCRM) fechadas(b *db.Condicoes) {
	f.onde(b)
	b.Raw("e.tipo IN ('ganha', 'perdida')")
	b.Add("(coalesce(o.ganha_em, o.perdida_em) AT TIME ZONE '"+tzCRM+"')::date >= ?::date", f.De)
	b.Add("(coalesce(o.ganha_em, o.perdida_em) AT TIME ZONE '"+tzCRM+"')::date <= ?::date", f.Ate)
}

func sqlGanhoPerda(f FiltroCRM) (string, []any) {
	b := &db.Condicoes{}
	f.fechadas(b)
	return `WITH r AS (SELECT e.tipo || ':' || coalesce(mp.id::text, '') id, e.tipo resultado,
			CASE WHEN e.tipo = 'ganha' THEN '' ELSE coalesce(mp.nome, 'Sem motivo (só observação)') END motivo,
			count(*)::int qtd, sum(o.valor)::numeric(14,2) valor,
			round(100.0 * count(*) / sum(count(*)) OVER (PARTITION BY e.tipo), 1) pct
		FROM crm_oportunidades o JOIN crm_oport_etapas e ON e.id = o.etapa_id LEFT JOIN motivos_perda mp ON mp.id = o.motivo_perda_id AND e.tipo = 'perdida'
		WHERE ` + joinE(b.Onde) + ` GROUP BY e.tipo, mp.id, mp.nome) `, b.Args
}

// GanhoPerdaCRM devolve os motivos de perda somados (e a linha dos ganhos) das oportunidades fechadas no período.
func GanhoPerdaCRM(ctx context.Context, tx pgx.Tx, f FiltroCRM) ([]LinhaGanhoPerdaCRM, ResumoGanhoPerdaCRM, error) {
	var res ResumoGanhoPerdaCRM
	f, err := f.periodo()
	if err != nil {
		return nil, res, err
	}
	base, args := sqlGanhoPerda(f)
	rows, err := tx.Query(ctx, base+`SELECT resultado, motivo, qtd, valor::text, pct::text FROM r ORDER BY resultado DESC, qtd DESC, motivo`, args...)
	if err != nil {
		return nil, res, err
	}
	defer rows.Close()
	out := []LinhaGanhoPerdaCRM{}
	for rows.Next() {
		var l LinhaGanhoPerdaCRM
		if err := rows.Scan(&l.Resultado, &l.Motivo, &l.Qtd, &l.Valor, &l.Pct); err != nil {
			return nil, res, err
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, res, err
	}
	rows.Close()
	res, err = ResumoGanhoPerda(ctx, tx, f)
	return out, res, err
}

// ResumoGanhoPerda soma ganhos e perdas fechados no período (a base da comparação com o período anterior).
func ResumoGanhoPerda(ctx context.Context, tx pgx.Tx, f FiltroCRM) (ResumoGanhoPerdaCRM, error) {
	var res ResumoGanhoPerdaCRM
	f, err := f.periodo()
	if err != nil {
		return res, err
	}
	b := &db.Condicoes{}
	f.fechadas(b)
	err = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE e.tipo = 'ganha')::int, count(*) FILTER (WHERE e.tipo = 'perdida')::int,
			coalesce(sum(o.valor) FILTER (WHERE e.tipo = 'ganha'), 0)::numeric(14,2)::text, coalesce(sum(o.valor) FILTER (WHERE e.tipo = 'perdida'), 0)::numeric(14,2)::text
		FROM crm_oportunidades o JOIN crm_oport_etapas e ON e.id = o.etapa_id WHERE `+joinE(b.Onde), b.Args...).
		Scan(&res.Ganhas, &res.Perdidas, &res.ValorGanho, &res.ValorPerdido)
	res.TaxaGanho = taxaGanho(res.Ganhas, res.Perdidas)
	return res, err
}

// ---------- Pipeline em aberto ----------

type LinhaPipelineCRM struct {
	ID, Grupo        string
	Qtd              int
	Valor, Ponderado string
	Atrasadas        int
}

func sqlPipeline(f FiltroCRM, porVendedor bool) (string, []any) {
	b := &db.Condicoes{}
	f.onde(b)
	b.Raw("e.tipo = 'aberta'")
	id, grupo, ordem, from := "e.id::text", "e.nome", "min(e.ordem)", ""
	if porVendedor {
		id, grupo, ordem, from = "fu.id::text", "fu.nome", "0", "JOIN funcionarios fu ON fu.id = o.vendedor_id"
	}
	return `WITH r AS (SELECT ` + id + ` id, ` + grupo + ` grupo, (` + ordem + `)::int ordem, count(*)::int qtd, sum(o.valor)::numeric(14,2) valor,
			sum(o.valor * coalesce(o.probabilidade, e.probabilidade) / 100)::numeric(14,2) ponderado,
			count(*) FILTER (WHERE coalesce(o.proxima_acao_em, o.previsao) < (now() AT TIME ZONE '` + tzCRM + `')::date)::int atrasadas
		FROM crm_oportunidades o JOIN crm_oport_etapas e ON e.id = o.etapa_id ` + from + ` WHERE ` + joinE(b.Onde) + ` GROUP BY ` + id + `, ` + grupo + `) `, b.Args
}

// PipelineCRM soma o que está em aberto agora, por etapa ou por vendedor (o período não vale: é a foto de hoje).
func PipelineCRM(ctx context.Context, tx pgx.Tx, f FiltroCRM, porVendedor bool) ([]LinhaPipelineCRM, error) {
	if err := rotas.GarantirEtapas(ctx, tx); err != nil {
		return nil, err
	}
	base, args := sqlPipeline(f, porVendedor)
	rows, err := tx.Query(ctx, base+`SELECT id, grupo, qtd, valor::text, ponderado::text, atrasadas FROM r ORDER BY ordem, valor DESC, grupo`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LinhaPipelineCRM{}
	for rows.Next() {
		var l LinhaPipelineCRM
		if err := rows.Scan(&l.ID, &l.Grupo, &l.Qtd, &l.Valor, &l.Ponderado, &l.Atrasadas); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ---------- Relatórios do catálogo ----------

func crmFiltrosBase(extra ...filtroDef) []RelatorioFiltro {
	return filtrosDe(append([]filtroDef{{"de", "Período de", TipoData, nil}, {"ate", "Período até", TipoData, nil}, {"vendedor_id", "Vendedor", TipoPessoa, nil}}, extra...))
}

func crmFunil() *Def {
	return &Def{Perms: PermsCRMFunil, AceitaLoja: true, LojaPadrao: "todas", PeriodoMes: true, Run: rodarCRMFunil,
		Info: RelatorioInfo{ID: "crm-funil", Grupo: GrupoVendas, Titulo: "Funil do CRM: conversão e tempo por etapa",
			Descricao:   "Das oportunidades criadas no período: quantas chegaram a cada etapa (ou além dela), a conversão entre etapas e a permanência média por oportunidade em cada uma. A loja da oportunidade é a do vendedor.",
			OrdemPadrao: "ordem", AbreGerado: true, Filtros: crmFiltrosBase(),
			Colunas: colunasDe([]colunaDef{
				{"ordem", "Ordem", TipoNumero, "pos", false, false}, {"etapa", "Etapa", TipoTexto, "lower(etapa)", true, false}, {"entraram", "Chegaram à etapa", TipoNumero, "entraram", true, false},
				{"pct_total", "% das criadas", TipoNumero, "nullif(pct_total, '')::numeric", true, false}, {"pct_anterior", "% da etapa anterior", TipoNumero, "nullif(pct_anterior, '')::numeric", true, false},
				{"tempo_dias", "Permanência média por oportunidade (dias)", TipoNumero, "nullif(tempo_dias, '')::numeric", true, false}, {"agora_qtd", "Hoje na etapa", TipoNumero, "agora_qtd", true, false},
				{"agora_valor", "Valor hoje na etapa", TipoDinheiro, "agora_valor", true, false},
			})}}
}

func rodarCRMFunil(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	f, err := escopoRelatorioCRM(ctx, tx, c)
	if err != nil {
		return out, err
	}
	if f, err = f.periodo(); err != nil {
		return out, err
	}
	if err := rotas.GarantirEtapas(ctx, tx); err != nil {
		return out, err
	}
	res, err := resumoFunil(ctx, tx, f)
	if err != nil {
		return out, err
	}
	base, args := sqlFunil(f)
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Criadas", Valor: fmt.Sprint(res.Criadas), Tipo: "numero", Detalhe: "oportunidades criadas no período"},
		{Rotulo: "Ganhas", Valor: fmt.Sprint(res.Ganhas), Tipo: "numero", Detalhe: "valor " + res.ValorGanho},
		{Rotulo: "Perdidas", Valor: fmt.Sprint(res.Perdidas), Tipo: "numero"},
		{Rotulo: "Em aberto", Valor: fmt.Sprint(res.EmAberto), Tipo: "numero"},
	}
	if res.TaxaGanho != "" {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Taxa de ganho", Valor: res.TaxaGanho + "%", Detalhe: "ganhas ÷ (ganhas + perdidas)", Percentual: res.TaxaGanho})
	}
	if res.CicloMedioDias != "" {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Ciclo até o ganho", Valor: res.CicloMedioDias + " dias", Detalhe: "da criação ao ganho, em média"})
	}
	return paginaFunil(ctx, tx, c, base, args, out)
}

// paginaFunil lê a página e o total numa consulta só (total_linhas é a contagem da janela).
func paginaFunil(ctx context.Context, tx pgx.Tx, c Consulta, base string, args []any, out Saida) (Saida, error) {
	var err error
	// x:ok sql: coluna e direção vêm das opções fechadas do relatório, filtros em args
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(r) FROM r ORDER BY %s %s, id", c.OrdemSQL, c.Direcao())+db.LimiteOffset(c.Limite, c.Offset), args)
	if err != nil {
		return out, err
	}
	if len(out.Linhas) > 0 {
		fmt.Sscan(out.Linhas[0]["total_linhas"], &out.Total)
	}
	if c.Exportar && out.Total > c.Limite {
		out.Linhas = nil
	}
	return out, nil
}

func paginaCRM(ctx context.Context, tx pgx.Tx, c Consulta, base string, args []any, out Saida) (Saida, error) {
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	var err error
	// x:ok sql: coluna e direção vêm das opções fechadas do relatório, filtros em args
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(r) FROM r ORDER BY %s %s, id", c.OrdemSQL, c.Direcao())+db.LimiteOffset(c.Limite, c.Offset), args)
	return out, err
}

func crmGanhosPerdas() *Def {
	return &Def{Perms: PermsCRMFunil, AceitaLoja: true, LojaPadrao: "todas", PeriodoMes: true, Run: rodarCRMGanhosPerdas,
		Info: RelatorioInfo{ID: "crm-ganhos-perdas", Grupo: GrupoVendas, Titulo: "Ganhos e perdas do CRM",
			Descricao:   "Oportunidades fechadas no período: ganhas e perdidas com os motivos da perda somados, e a comparação com o período anterior de mesma duração.",
			OrdemPadrao: "qtd", OrdemDesc: true, AbreGerado: true, Filtros: crmFiltrosBase(),
			Colunas: colunasDe([]colunaDef{
				{"resultado", "Resultado", TipoTexto, "resultado", true, false}, {"motivo", "Motivo da perda", TipoTexto, "lower(motivo)", true, false},
				{"qtd", "Oportunidades", TipoNumero, "qtd", true, false}, {"valor", "Valor", TipoDinheiro, "valor", true, false}, {"pct", "% do resultado", TipoNumero, "pct", true, false},
			})}}
}

func rodarCRMGanhosPerdas(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	f, err := escopoRelatorioCRM(ctx, tx, c)
	if err != nil {
		return out, err
	}
	if f, err = f.periodo(); err != nil {
		return out, err
	}
	atual, err := ResumoGanhoPerda(ctx, tx, f)
	if err != nil {
		return out, err
	}
	ant, err := ResumoGanhoPerda(ctx, tx, f.Anterior())
	if err != nil {
		return out, err
	}
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Ganhas", Valor: fmt.Sprint(atual.Ganhas), Tipo: "numero", Detalhe: fmt.Sprintf("anterior: %d · valor %s", ant.Ganhas, atual.ValorGanho)},
		{Rotulo: "Perdidas", Valor: fmt.Sprint(atual.Perdidas), Tipo: "numero", Detalhe: fmt.Sprintf("anterior: %d · valor %s", ant.Perdidas, atual.ValorPerdido)},
	}
	if atual.TaxaGanho != "" {
		d := "sem fechamentos no período anterior"
		if ant.TaxaGanho != "" {
			d = "anterior: " + ant.TaxaGanho + "%"
		}
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Taxa de ganho", Valor: atual.TaxaGanho + "%", Detalhe: d, Percentual: atual.TaxaGanho})
	}
	base, args := sqlGanhoPerda(f)
	if err := tx.QueryRow(ctx, base+`SELECT count(*)::int FROM r`, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	return paginaCRM(ctx, tx, c, base, args, out)
}

func crmPipeline() *Def {
	return &Def{Perms: PermsCRMFunil, AceitaLoja: true, LojaPadrao: "todas", Run: rodarCRMPipeline,
		Info: RelatorioInfo{ID: "crm-pipeline", Grupo: GrupoVendas, Titulo: "Pipeline do CRM",
			Descricao:   "A loja da oportunidade é a do vendedor. Valor das oportunidades em aberto hoje, por etapa ou por vendedor, com o valor ponderado pela probabilidade e as com ação vencida.",
			OrdemPadrao: "valor", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{{"vendedor_id", "Vendedor", TipoPessoa, nil}, {"agrupar", "Agrupar", TipoEscolha, []RelatorioOpcao{{"etapa", "Por etapa"}, {"vendedor", "Por vendedor"}}}}),
			Colunas: colunasDe([]colunaDef{
				{"grupo", "Grupo", TipoTexto, "lower(grupo)", true, false}, {"qtd", "Oportunidades", TipoNumero, "qtd", true, false}, {"valor", "Valor em aberto", TipoDinheiro, "valor", true, false},
				{"ponderado", "Valor ponderado", TipoDinheiro, "ponderado", true, false}, {"atrasadas", "Com ação vencida", TipoNumero, "atrasadas", true, false},
			})}}
}

func rodarCRMPipeline(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	f, err := escopoRelatorioCRM(ctx, tx, c)
	if err != nil {
		return out, err
	}
	if err := rotas.GarantirEtapas(ctx, tx); err != nil {
		return out, err
	}
	base, args := sqlPipeline(f, c.F["agrupar"] == "vendedor")
	var qtd int
	var valor, pond string
	if err := tx.QueryRow(ctx, base+`SELECT count(*)::int, coalesce(sum(qtd), 0)::int, coalesce(sum(valor), 0)::text, coalesce(sum(ponderado), 0)::text FROM r`, args...).Scan(&out.Total, &qtd, &valor, &pond); err != nil {
		return out, err
	}
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Em aberto", Valor: fmt.Sprint(qtd), Tipo: "numero", Detalhe: "oportunidades"},
		{Rotulo: "Valor em aberto", Valor: valor, Tipo: "dinheiro"},
		{Rotulo: "Valor ponderado", Valor: pond, Tipo: "dinheiro", Detalhe: "pela probabilidade de cada uma"},
	}
	return paginaCRM(ctx, tx, c, base, args, out)
}
