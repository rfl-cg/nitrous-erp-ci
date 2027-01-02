package relatorios

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
)

// Relatórios fiscais (R-11): NF-e (modelo 55) e NFC-e (modelo 65), só leitura sobre notas_fiscais e nota_itens.
// A referência (print 669–682) tem cartões Notas/Valor total, o bloco Impostos e a lista; as abas por CFOP, NCM,
// situação e forma de pagamento são acréscimos nossos (PENDENCIAS.md, R-11).

// situacaoNotaSQL traduz o status da nota nos rótulos da referência (Aprovada, Reprovada, Em aberto, Corrigida…).
const situacaoNotaSQL = `CASE n.status
 WHEN 'autorizada' THEN CASE WHEN EXISTS(SELECT 1 FROM nota_eventos e WHERE e.nota_id=n.id AND e.tipo='carta_correcao' AND e.status='registrado') THEN 'Corrigida' ELSE 'Aprovada' END
 WHEN 'rascunho' THEN CASE WHEN n.forma_emissao=9 THEN 'Em contingência' ELSE 'Em aberto' END
 WHEN 'rejeitada' THEN 'Reprovada'
 WHEN 'denegada' THEN 'Denegada'
 WHEN 'cancelada' THEN 'Cancelada'
 WHEN 'inutilizada' THEN 'Inutilizada'
 ELSE n.status END`

var opcoesSituacaoNota = []RelatorioOpcao{{"todas", "Todas"}, {"rascunho", "Em aberto"}, {"autorizada", "Aprovada"}, {"rejeitada", "Reprovada"}, {"denegada", "Denegada"}, {"cancelada", "Cancelada"}, {"corrigida", "Corrigida"}, {"inutilizada", "Inutilizada"}, {"contingencia", "Em contingência"}}

func relatorioNFe() *Def  { return relatorioNotas(55) }
func relatorioNFCe() *Def { return relatorioNotas(65) }
func relatorioNotas(modelo int) *Def {
	id, titulo, desc, nomeCol := "nfe", "NF-e", "NF-e do período com destinatário, valores e situação.", "Razão social/Nome"
	filtros := []filtroDef{{"de", "Período de emissão de", TipoData, nil}, {"ate", "Período de emissão até", TipoData, nil}, {"numero", "Número", TipoTexto, nil}, {"tipo", "Tipo", TipoEscolha, []RelatorioOpcao{{"entrada", "Entrada"}, {"saida", "Saída"}}}, {"situacao", "Situação", TipoEscolha, opcoesSituacaoNota}, {"natureza", "Natureza da operação", TipoTexto, nil}}
	colunas := []colunaDef{{"numero", "Nº", TipoNumero, "numero", true, false}, {"data", "Data", TipoData, "data", true, false}, {"nome", nomeCol, TipoTexto, "lower(nome)", true, false}, {"total", "Total", TipoDinheiro, "total", true, false}, {"situacao", "Situação", TipoSelo, "situacao", true, false},
		{"tipo", "Tipo", TipoTexto, "tipo", false, false}, {"documento", "CNPJ/CPF", TipoTexto, "documento", false, false}, {"natureza", "Natureza", TipoTexto, "lower(natureza)", false, false},
		{"icms", "ICMS", TipoDinheiro, "icms", false, false}, {"icms_st", "ICMS-ST", TipoDinheiro, "icms_st", false, false}, {"ipi", "IPI", TipoDinheiro, "ipi", false, false}, {"pis", "PIS", TipoDinheiro, "pis", false, false}, {"cofins", "COFINS", TipoDinheiro, "cofins", false, false},
		{"loja", "Loja", TipoTexto, "lower(loja)", false, false}, {"serie", "Série", TipoNumero, "serie", false, false}, {"chave", "Chave de acesso", TipoTexto, "chave", false, false}}
	if modelo == 65 {
		id, titulo, desc, nomeCol = "nfce", "NFC-e", "NFC-e do período com consumidor, valores e situação.", "Consumidor/Nome"
		filtros = []filtroDef{{"de", "Período de emissão de", TipoData, nil}, {"ate", "Período de emissão até", TipoData, nil}, {"numero", "Número", TipoTexto, nil}, {"situacao", "Situação", TipoEscolha, opcoesSituacaoNota}}
		colunas = []colunaDef{{"numero", "Nº", TipoNumero, "numero", true, false}, {"data", "Data", TipoData, "data", true, false}, {"nome", nomeCol, TipoTexto, "lower(nome)", true, false}, {"total", "Total", TipoDinheiro, "total", true, false}, {"situacao", "Situação", TipoSelo, "situacao", true, false},
			{"documento", "CPF", TipoTexto, "documento", false, false}, {"icms", "ICMS", TipoDinheiro, "icms", false, false}, {"pis", "PIS", TipoDinheiro, "pis", false, false}, {"cofins", "COFINS", TipoDinheiro, "cofins", false, false},
			{"loja", "Loja", TipoTexto, "lower(loja)", false, false}, {"serie", "Série", TipoNumero, "serie", false, false}, {"chave", "Chave de acesso", TipoTexto, "chave", false, false}}
	}
	return &Def{Perms: []string{"relatorios.fiscal.ver", "fiscal.notas.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarNotas(modelo),
		Info: RelatorioInfo{ID: id, Grupo: GrupoFiscal, Titulo: titulo, Descricao: desc, OrdemPadrao: "data", OrdemDesc: true, AbreGerado: true, Filtros: filtrosDe(filtros), Colunas: colunasDe(colunas)}}
}

// condicaoSituacaoNota: sem filtro vale «Aprovada» (padrão da referência); «todas» tira o filtro.
func condicaoSituacaoNota(v string) (string, error) {
	switch v {
	case "", "autorizada":
		return "n.status='autorizada'", nil
	case "todas":
		return "", nil
	case "rascunho", "rejeitada", "denegada", "cancelada", "inutilizada":
		return "n.status='" + v + "'", nil
	case "corrigida":
		return "n.status='autorizada' AND EXISTS(SELECT 1 FROM nota_eventos e WHERE e.nota_id=n.id AND e.tipo='carta_correcao' AND e.status='registrado')", nil
	case "contingencia":
		return "n.forma_emissao=9", nil
	}
	return "", apperr.Invalid(map[string]string{"situacao": "Valor inválido para este filtro."})
}

func filtrosNotas(modelo int, c Consulta, b *db.Condicoes) error {
	b.Raw("n.deleted_at IS NULL")
	b.Raw(fmt.Sprintf("n.modelo=%d", modelo))
	if c.LojasFiltrar {
		b.Add("n.loja_id=ANY(?::uuid[])", c.Lojas)
	}
	cond, err := condicaoSituacaoNota(c.F["situacao"])
	if err != nil {
		return err
	}
	if cond != "" {
		b.Raw("(" + cond + ")")
	}
	b.AddPeriodoDia("n.emissao", c.F["de"], c.F["ate"])
	if v := c.F["numero"]; v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return apperr.Invalid(map[string]string{"numero": "Informe o número da nota."})
		}
		b.Add("n.numero=?", n)
	}
	switch c.F["tipo"] {
	case "entrada":
		b.Raw("n.tipo_operacao=0")
	case "saida":
		b.Raw("n.tipo_operacao=1")
	}
	if v := c.F["natureza"]; v != "" {
		b.Add("n.natureza_nome ILIKE '%'||?||'%'", db.EscaparLike(v))
	}
	return nil
}

func rodarNotas(modelo int) Runner {
	return func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
		var out Saida
		b := &db.Condicoes{}
		if err := filtrosNotas(modelo, c, b); err != nil {
			return out, err
		}
		onde := strings.Join(b.Onde, " AND ")
		base := `WITH n AS (SELECT n.id,n.numero,n.serie,(n.emissao AT TIME ZONE 'America/Sao_Paulo')::date::text data,coalesce(nullif(n.destinatario->>'nome',''),'------') nome,coalesce(n.destinatario->>'documento','') documento,
 n.natureza_nome natureza,CASE WHEN n.tipo_operacao=0 THEN 'Entrada' ELSE 'Saída' END tipo,n.total,` + situacaoNotaSQL + ` situacao,n.total_icms icms,n.total_st icms_st,n.total_ipi ipi,n.total_pis pis,n.total_cofins cofins,l.nome loja,coalesce(n.chave,'') chave,n.pagamentos
 FROM notas_fiscais n JOIN lojas l ON l.id=n.loja_id WHERE ` + onde + `) `
		var total, icms, st, ipi, pis, cofins decimal.Decimal
		if err := tx.QueryRow(ctx, base+`SELECT count(*)::int,coalesce(sum(total),0),coalesce(sum(icms),0),coalesce(sum(icms_st),0),coalesce(sum(ipi),0),coalesce(sum(pis),0),coalesce(sum(cofins),0) FROM n`, b.Args...).Scan(&out.Total, &total, &icms, &st, &ipi, &pis, &cofins); err != nil {
			return out, err
		}
		if c.Exportar && out.Total > c.Limite {
			return out, nil
		}
		rotuloQtd, detalheQtd := "Notas", "emitidas no período"
		if modelo == 65 {
			rotuloQtd, detalheQtd = "Cupons", "NFC-e no período"
		}
		out.Cartoes = []RelatorioCartao{{Rotulo: rotuloQtd, Valor: fmt.Sprint(out.Total), Tipo: "numero", Detalhe: detalheQtd}, {Rotulo: "Valor total", Valor: total.StringFixed(2), Tipo: "dinheiro", Detalhe: "soma das notas"}}
		// FCP e DIFAL ficam só nos itens (nota_itens.tributos); ICMS-ST vem do total da nota.
		var fcp, difal decimal.Decimal
		if err := tx.QueryRow(ctx, base+`SELECT coalesce(sum(coalesce(nullif(i.tributos#>>'{icms,valor_fcp}','')::numeric,0)+coalesce(nullif(i.tributos#>>'{difal,valor_fcp}','')::numeric,0)),0),`+fiscal.DIFALDestinoSQL+` FROM nota_itens i WHERE i.nota_id IN (SELECT id FROM n)`, b.Args...).Scan(&fcp, &difal); err != nil {
			return out, err
		}
		imp := func(r string, v decimal.Decimal) RelatorioCartao {
			return RelatorioCartao{Rotulo: r, Valor: v.StringFixed(2), Tipo: "dinheiro"}
		}
		out.Impostos = []RelatorioCartao{imp("ICMS", icms)}
		if modelo == 55 {
			out.Impostos = append(out.Impostos, imp("IPI", ipi))
		}
		out.Impostos = append(out.Impostos, imp("PIS", pis), imp("COFINS", cofins))
		if st.Sign() != 0 {
			out.Impostos = append(out.Impostos, imp("ICMS-ST", st))
		}
		if fcp.Sign() != 0 {
			out.Impostos = append(out.Impostos, imp("FCP", fcp))
		}
		if difal.Sign() != 0 {
			out.Impostos = append(out.Impostos, imp("DIFAL", difal))
		}
		var err error
		out.TituloLinhas = "Notas fiscais"
		if modelo == 65 {
			out.TituloLinhas = "Cupons fiscais"
		}
		// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
		if out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT to_jsonb(x)-'pagamentos' FROM (SELECT n.* FROM n ORDER BY %s %s,id%s) x", c.OrdemSQL, c.Direcao(), c.SQLJanela()), b.Args); err != nil || c.Exportar {
			return out, err
		}
		out.Extras, err = abasNotas(ctx, tx, modelo, base, b.Args)
		return out, err
	}
}

// abasNotas são as visões acrescentadas à referência: por situação, por CFOP, por NCM e, na NFC-e, por forma de pagamento.
// Somam as mesmas notas do filtro; não paginam nem exportam.
func abasNotas(ctx context.Context, tx pgx.Tx, modelo int, base string, args []any) ([]BlocoSaida, error) {
	cols := func(chave, titulo, rotuloValor string) []RelatorioColuna {
		cs := colunasDe([]colunaDef{{chave, titulo, TipoTexto, "", true, false}, {"notas", "Notas", TipoNumero, "", true, false}, {"valor", rotuloValor, TipoDinheiro, "", true, false}, {"icms", "ICMS", TipoDinheiro, "", true, false}})
		if modelo == 55 {
			cs = append(cs, colunasDe([]colunaDef{{"ipi", "IPI", TipoDinheiro, "", true, false}})...)
		}
		return append(cs, colunasDe([]colunaDef{{"pis", "PIS", TipoDinheiro, "", true, false}, {"cofins", "COFINS", TipoDinheiro, "", true, false}})...)
	}
	var abas []BlocoSaida
	linhas, err := jsonLinhas(ctx, tx, base+`SELECT row_to_json(x) FROM (SELECT situacao,count(*)::int notas,sum(total) valor,sum(icms) icms,sum(ipi) ipi,sum(pis) pis,sum(cofins) cofins FROM n GROUP BY situacao ORDER BY situacao) x`, args)
	if err != nil {
		return nil, err
	}
	abas = append(abas, BlocoSaida{Titulo: "Por situação", Colunas: cols("situacao", "Situação", "Valor"), Linhas: linhas})
	for _, a := range []struct{ chave, titulo, expr, ordem string }{{"cfop", "Por CFOP", "i.cfop", "i.cfop"}, {"ncm", "Por NCM", "i.ncm", "i.ncm"}} {
		linhas, err = jsonLinhas(ctx, tx, base+`SELECT row_to_json(x) FROM (SELECT coalesce(nullif(`+a.expr+`,''),'—') `+a.chave+`,count(DISTINCT i.nota_id)::int notas,sum(i.subtotal) valor,
 sum(coalesce(nullif(i.tributos#>>'{icms,valor}','')::numeric,0)) icms,sum(coalesce(nullif(i.tributos#>>'{ipi,valor}','')::numeric,0)) ipi,sum(coalesce(nullif(i.tributos#>>'{pis,valor}','')::numeric,0)) pis,sum(coalesce(nullif(i.tributos#>>'{cofins,valor}','')::numeric,0)) cofins
 FROM nota_itens i WHERE i.nota_id IN (SELECT id FROM n) GROUP BY `+a.expr+` ORDER BY `+a.ordem+`) x`, args)
		if err != nil {
			return nil, err
		}
		abas = append(abas, BlocoSaida{Titulo: a.titulo, Colunas: cols(a.chave, strings.ToUpper(a.chave), "Valor dos itens"), Linhas: linhas})
	}
	if modelo == 65 {
		linhas, err = jsonLinhas(ctx, tx, base+`SELECT row_to_json(x) FROM (SELECT coalesce(nullif(p->>'forma_nome',''),CASE WHEN p->>'meio' IS NULL THEN 'Não informada' ELSE 'Meio '||(p->>'meio') END) forma,count(DISTINCT n.id)::int notas,sum(coalesce(nullif(p->>'valor','')::numeric,0)-coalesce(nullif(p->>'troco','')::numeric,0)) valor FROM n, jsonb_array_elements(n.pagamentos) p GROUP BY 1 ORDER BY 1) x`, args)
		if err != nil {
			return nil, err
		}
		abas = append(abas, BlocoSaida{Titulo: "Por forma de pagamento", Colunas: colunasDe([]colunaDef{{"forma", "Forma de pagamento", TipoTexto, "", true, false}, {"notas", "Cupons", TipoNumero, "", true, false}, {"valor", "Valor", TipoDinheiro, "", true, false}}), Linhas: linhas})
	}
	return abas, nil
}
