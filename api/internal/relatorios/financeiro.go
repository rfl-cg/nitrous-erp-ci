package relatorios

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
)

// Contas a pagar, Contas a receber e Extrato (prints 611–638): leem os lançamentos do Financeiro (tabela lancamentos) e
// reaproveitam as contas dele: total = valor + juros − desconto, saldo = total − pago (financeiro.TotalSQL e SaldoSQL) e o
// saldo anterior das contas bancárias do fluxo de caixa. Cancelados e excluídos ficam de fora; transferências entre contas
// só entram com «Exibir transferências».
//
// Contas a pagar e a receber filtram o período pelo vencimento. O Extrato usa a data do movimento: Entradas, Saídas e Saldo
// somam as baixas (lancamento_baixas, não estornadas) feitas no período, com o mesmo efeito do fluxo de caixa e a conta pela
// baixa; o que ainda está em aberto com vencimento no período é a projeção do Saldo previsto.

type modoFin int

const (
	finPagar modoFin = iota
	finReceber
	finExtrato
	finPlano
	finCentro
)

var (
	opcoesEntidade   = []RelatorioOpcao{{"cliente", "Cliente"}, {"fornecedor", "Fornecedor"}, {"transportadora", "Transportadora"}, {"funcionario", "Funcionário"}, {"outros", "Outros"}}
	opcoesSituacaoFi = []RelatorioOpcao{{"aberto", "Em aberto"}, {"atrasado", "Em atraso"}, {"confirmado", "Confirmado"}}
	opcoesMovimento  = []RelatorioOpcao{{"pagamentos", "Somente pagamentos"}, {"recebimentos", "Somente recebimentos"}}
)

func filtrosFinanceiro(modo modoFin) []RelatorioFiltro {
	periodo := "Período"
	if modo != finExtrato {
		periodo = "Vencimento"
	}
	defs := []filtroDef{
		{"de", periodo + " de", TipoData, nil}, {"ate", periodo + " até", TipoData, nil},
		{"competencia_de", "Competência de", TipoData, nil}, {"competencia_ate", "Competência até", TipoData, nil},
		{"entidade", "Entidade", TipoEscolha, opcoesEntidade}, {"nome", "Nome da entidade", TipoTexto, nil},
	}
	if modo == finExtrato {
		defs = append(defs, filtroDef{"movimentacao", "Movimentação", TipoEscolha, opcoesMovimento})
	}
	defs = append(defs,
		filtroDef{"plano_conta_id", "Plano de contas", TipoTexto, nil}, filtroDef{"descricao", "Descrição", TipoTexto, nil},
		filtroDef{"valor_de", "Valor de", TipoTexto, nil}, filtroDef{"valor_ate", "Valor até", TipoTexto, nil},
		filtroDef{"situacao", "Situação", TipoEscolha, opcoesSituacaoFi},
		filtroDef{"conta_bancaria_id", "Conta bancária", TipoTexto, nil}, filtroDef{"forma_id", "Forma de pagamento", TipoTexto, nil}, filtroDef{"centro_custo_id", "Centro de custo", TipoTexto, nil},
		filtroDef{"detalhado", "Exibir relatório detalhado", TipoEscolha, opcoesSimNao}, filtroDef{"exibir_transferencias", "Exibir transferências", TipoEscolha, opcoesSimNao})
	if modo == finExtrato {
		defs = append(defs, filtroDef{"saldo_anterior", "Mostrar saldo anterior", TipoEscolha, opcoesSimNao})
	}
	return filtrosDe(defs)
}

func colunasFinanceiro(modo modoFin) []RelatorioColuna {
	defs := []colunaDef{{"entidade", "Destinado à", TipoTexto, "lower(entidade)", true, false}}
	if modo == finExtrato {
		defs = append(defs, colunaDef{"documento", "CPF/CNPJ", TipoTexto, "doc", true, false})
	} else {
		defs = append(defs, colunaDef{"cpf", "CPF", TipoTexto, "doc", true, false}, colunaDef{"cnpj", "CNPJ", TipoTexto, "doc", true, false})
	}
	defs = append(defs, colunaDef{"descricao", "Descrição", TipoTexto, "lower(descricao)", true, false})
	if modo == finExtrato {
		defs = append(defs, colunaDef{"data", "Data", TipoData, "data", true, false}, colunaDef{"situacao", "Situação", TipoSelo, "situacao", true, false}, colunaDef{"valor", "Valor", TipoDinheiro, "valor", true, false})
	} else {
		defs = append(defs, colunaDef{"vencimento", "Data de vencimento", TipoData, "venc", true, false}, colunaDef{"situacao", "Situação", TipoSelo, "situacao", true, false},
			colunaDef{"valor", "Valor", TipoDinheiro, "valor", true, false}, colunaDef{"valor_total", "Valor total", TipoDinheiro, "valor_total", true, false})
	}
	defs = append(defs, colunaDef{"codigo", "Código", TipoNumero, "codigo", false, false}, colunaDef{"plano", "Plano de contas", TipoTexto, "plano", false, false})
	if modo == finExtrato {
		defs = append(defs, colunaDef{"forma", "Forma de pagamento", TipoTexto, "forma", false, false}, colunaDef{"conta", "Conta bancária", TipoTexto, "conta", false, false},
			colunaDef{"vencimento", "Data de vencimento", TipoData, "venc", false, false}, colunaDef{"competencia", "Data de competência", TipoData, "competencia", false, false},
			colunaDef{"centro", "Centro de custo", TipoTexto, "lower(centro)", false, false}, colunaDef{"nfe", "NF-e", TipoTexto, "nfe", false, false}, colunaDef{"nfse", "NFS-e", TipoTexto, "nfse", false, false})
	} else {
		defs = append(defs, colunaDef{"centro", "Centro de custo", TipoTexto, "lower(centro)", false, false}, colunaDef{"forma", "Forma de pagamento", TipoTexto, "forma", false, false},
			colunaDef{"conta", "Conta bancária", TipoTexto, "conta", false, false}, colunaDef{"competencia", "Data de competência", TipoData, "competencia", false, false},
			colunaDef{"confirmacao", "Data de confirmação", TipoData, "confirmacao", false, false}, colunaDef{"desconto", "Desconto", TipoDinheiro, "desconto", false, false}, colunaDef{"juros", "Juros", TipoDinheiro, "juros", false, false})
		if modo == finReceber {
			defs = append(defs, colunaDef{"taxa_banco", "Taxa banco", TipoDinheiro, "taxa_banco", false, false}, colunaDef{"taxa_operadora", "Taxa operadora", TipoDinheiro, "taxa_operadora", false, false},
				colunaDef{"nfe", "NF-e", TipoTexto, "nfe", false, false}, colunaDef{"nfse", "NFS-e", TipoTexto, "nfse", false, false})
		} else {
			defs = append(defs, colunaDef{"nfe", "NF-e", TipoTexto, "nfe", false, false})
		}
	}
	defs = append(defs, colunaDef{"loja", "Loja", TipoTexto, "loja", false, false})
	return colunasDe(defs)
}

func contasPagar() *Def {
	return &Def{Perms: []string{"relatorios.financeiro.ver", "financeiro.pagar.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarFinanceiro(finPagar), Extras: []string{"lancamento"},
		Info: RelatorioInfo{ID: "contas-a-pagar", Grupo: GrupoFinanceiro, Titulo: "Contas a pagar", Descricao: "Contas a pagar do período, o que já foi pago e o que está em aberto ou atrasado.",
			OrdemPadrao: "vencimento", AbreGerado: true, Filtros: filtrosFinanceiro(finPagar), Colunas: colunasFinanceiro(finPagar)}}
}

func contasReceber() *Def {
	return &Def{Perms: []string{"relatorios.financeiro.ver", "financeiro.receber.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarFinanceiro(finReceber), Extras: []string{"lancamento"},
		Info: RelatorioInfo{ID: "contas-a-receber", Grupo: GrupoFinanceiro, Titulo: "Contas a receber", Descricao: "Contas a receber do período, o que já foi recebido e o que está em aberto ou atrasado, com as taxas.",
			OrdemPadrao: "vencimento", AbreGerado: true, Filtros: filtrosFinanceiro(finReceber), Colunas: colunasFinanceiro(finReceber)}}
}

func extrato() *Def {
	return &Def{Perms: []string{"relatorios.financeiro.ver", "financeiro.pagar.ver", "financeiro.receber.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarFinanceiro(finExtrato), Extras: []string{"lancamento"},
		Info: RelatorioInfo{ID: "extrato", Grupo: GrupoFinanceiro, Titulo: "Extrato", Descricao: "Entradas e saídas do período, com saldo, saldo previsto e totais por entidade.",
			OrdemPadrao: "data", AbreGerado: true, Filtros: filtrosFinanceiro(finExtrato), Colunas: colunasFinanceiro(finExtrato)}}
}

// valorFiltro lê o valor mínimo ou máximo digitado por num.Texto («1.234,56» ou «1234.56»; DUP-121).
func valorFiltro(campo, v string) (decimal.Decimal, error) {
	d, ok := num.Texto(v)
	if !ok {
		return d, apperr.Invalid(map[string]string{campo: "Informe um valor, ex.: 150,00."})
	}
	return d, nil
}

func rodarFinanceiro(modo modoFin) Runner {
	return func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
		var out Saida
		hoje := "'" + br.Hoje() + "'::date"
		b := &db.Condicoes{}
		b.Raw("l.deleted_at IS NULL AND l.cancelado_em IS NULL")
		agr := modo == finPlano || modo == finCentro
		ext := modo == finExtrato || agr
		arg := b.Param
		var bPer, aPer, bConta, aConta string // período e conta: na baixa (b) e no vencimento do que está em aberto (l)
		switch {
		case modo == finPagar:
			b.Raw("l.tipo='pagar'")
		case modo == finReceber:
			b.Raw("l.tipo='receber'")
		case c.F["movimentacao"] == "pagamentos":
			b.Raw("l.tipo='pagar'")
		case c.F["movimentacao"] == "recebimentos":
			b.Raw("l.tipo='receber'")
		}
		if c.LojasFiltrar {
			b.Add("l.loja_id = ANY(?::uuid[])", c.Lojas)
		}
		// PERM-05: o relatório herda o escopo de contas a receber (as contas a pagar não têm dono de vendedor e seguem como estão).
		if pred, err := acesso.Escopo(ctx, tx, acesso.DomReceber, acesso.OpVer); err != nil {
			return out, err
		} else if sql := pred.SQL("l", arg); sql != "" {
			b.Raw("(l.tipo <> 'receber' OR " + sql + ")")
		}
		if c.F["exibir_transferencias"] != "sim" {
			b.Raw("l.transferencia_id IS NULL")
		}
		st := "(CASE WHEN s.quitado THEN 'confirmado' WHEN l.vencimento < " + hoje + " THEN 'atrasado' ELSE 'aberto' END)"
		data := "l.vencimento"
		if ext {
			data = "coalesce(bx.dt,l.vencimento)"
		}
		for _, f := range []struct{ col, op, v string }{{"l.vencimento", ">=", c.F["de"]}, {"l.vencimento", "<=", c.F["ate"]}, {"l.competencia", ">=", c.F["competencia_de"]}, {"l.competencia", "<=", c.F["competencia_ate"]}} {
			if f.v == "" {
				continue
			}
			if ext && f.col == "l.vencimento" {
				p := arg(f.v) + "::date"
				bPer += " AND b.data" + f.op + p
				aPer += " AND l.vencimento" + f.op + p
				continue
			}
			b.Add(f.col+f.op+"?::date", f.v)
		}
		for _, f := range []struct{ id, col string }{{"forma_id", "l.forma_pagamento_id"}, {"conta_bancaria_id", "l.conta_bancaria_id"}} {
			v := c.F[f.id]
			if v == "" {
				continue
			}
			if err := confereTexto(ctx, tx, v, f.id); err != nil {
				return out, err
			}
			if ext && f.id == "conta_bancaria_id" {
				p := arg(v)
				bConta, aConta = " AND b.conta_id="+p, " AND l.conta_bancaria_id="+p
				continue
			}
			b.Add(f.col+"=?", v)
		}
		// plano de contas e centro de custo valem também para as linhas do rateio, como na lista do Financeiro
		if v := c.F["plano_conta_id"]; v != "" {
			if err := confereTexto(ctx, tx, v, "plano_conta_id"); err != nil {
				return out, err
			}
			b.Add("(l.plano_conta_id IN (SELECT id FROM plano_contas WHERE codigo=(SELECT codigo FROM plano_contas WHERE id=?::uuid) OR codigo LIKE (SELECT codigo FROM plano_contas WHERE id=?::uuid)||'.%') OR EXISTS(SELECT 1 FROM lancamento_rateios r JOIN plano_contas p ON p.id=r.plano_conta_id WHERE r.lancamento_id=l.id AND (p.codigo=(SELECT codigo FROM plano_contas WHERE id=?::uuid) OR p.codigo LIKE (SELECT codigo FROM plano_contas WHERE id=?::uuid)||'.%')))", v)
		}
		if v := c.F["centro_custo_id"]; v != "" {
			if err := confereTexto(ctx, tx, v, "centro_custo_id"); err != nil {
				return out, err
			}
			b.Add("(l.centro_custo_id=? OR EXISTS(SELECT 1 FROM lancamento_rateios r WHERE r.lancamento_id=l.id AND r.centro_custo_id=?))", v)
		}
		switch e := c.F["entidade"]; e {
		case "cliente", "fornecedor", "transportadora":
			b.Add("p.papel=?", e)
		case "funcionario":
			b.Raw("l.funcionario_id IS NOT NULL")
		case "outros":
			b.Raw("l.pessoa_id IS NULL AND l.funcionario_id IS NULL")
		}
		if v := c.F["nome"]; v != "" {
			b.Add("(p.razao_social ILIKE ? OR p.nome ILIKE ? OR fu.nome ILIKE ?)", db.Contem(v))
		}
		if v := c.F["descricao"]; v != "" {
			b.Add("l.descricao ILIKE ?", db.Contem(v))
		}
		for _, f := range []struct{ id, op string }{{"valor_de", ">="}, {"valor_ate", "<="}} {
			if v := c.F[f.id]; v != "" {
				d, err := valorFiltro(f.id, v)
				if err != nil {
					return out, err
				}
				b.Add(financeiro.TotalSQL+f.op+"?", d)
			}
		}
		if v := c.F["situacao"]; v != "" {
			b.Add(st+"=?", v)
		}
		c.filtrarExtra(b, "l")

		// a pagar sai negativo nos valores (como as Saídas do Extrato); o Extrato já assina por lançamento abaixo
		sinal, sg := "1", "1"
		if modo == finPagar {
			sinal, sg = "-1", "-1"
		}
		if ext {
			sinal = "(CASE l.tipo WHEN 'pagar' THEN -1 ELSE 1 END)"
			// entra o lançamento com baixa no período (e na conta) ou em aberto com vencimento no período (e na conta)
			b.Raw("(bx.ef IS NOT NULL OR (NOT s.quitado" + aPer + aConta + "))")
		}
		total := financeiro.TotalSQL
		realS, abertoS := "0", "0" // movimento realizado (baixas do período) e projeção (saldo em aberto), com sinal
		valorSQL, totS := sinal+"*l.valor", sinal+"*"+total
		rateioOrdem := "0"
		if ext {
			realS = "coalesce(bx.ef,0)"
			abertoS = "(CASE WHEN NOT s.quitado" + aPer + aConta + " THEN " + sinal + "*" + financeiro.SaldoSQL + " ELSE 0 END)"
			valorSQL = "(" + realS + "+" + abertoS + ")"
			totS = valorSQL
		}
		taxaBanco, taxaOp := "0", "0"
		if modo == finReceber {
			taxaBanco, taxaOp = "fp.taxa_banco", "round("+total+"*fp.taxa_operadora/100,2)"
		}
		bx := ""
		if ext {
			bx = ` LEFT JOIN LATERAL (SELECT sum(` + financeiro.EfeitoBaixaSQL + `) ef,max(b.data) dt FROM lancamento_baixas b
 WHERE b.lancamento_id=l.id AND b.estornada_em IS NULL` + bPer + bConta + `) bx ON true`
		}
		planoJoin := "JOIN plano_contas pc ON pc.id=l.plano_conta_id"
		centroJoin := "cc.id=l.centro_custo_id"
		if agr {
			rateioOrdem = "rt.ordem"
			// Rateios substituem a classificação principal e distribuem realizado e saldo em aberto.
			planoJoin = `LEFT JOIN LATERAL (SELECT r.plano_conta_id,r.centro_custo_id,r.percentual/100 fator,r.ordem, max(r.ordem) OVER () ultima FROM lancamento_rateios r WHERE r.lancamento_id=l.id
 UNION ALL SELECT l.plano_conta_id,l.centro_custo_id,1,1,1 WHERE NOT EXISTS(SELECT 1 FROM lancamento_rateios r WHERE r.lancamento_id=l.id)) rt ON true JOIN plano_contas pc ON pc.id=rt.plano_conta_id`
			centroJoin = "cc.id=rt.centro_custo_id"
			valorSQL = "(round((" + valorSQL + ")*rt.fator,2) + CASE WHEN rt.ordem=rt.ultima THEN (" + valorSQL + ")-sum(round((" + valorSQL + ")*rt.fator,2)) OVER (PARTITION BY l.id) ELSE 0 END)"
		}

		doc := "coalesce(p.documento,fu.cpf,'')"
		// CPF tem 11 números e CNPJ, 14. O CNPJ alfanumérico (14 posições que terminam em 2 dígitos) vai para CNPJ, mesmo quando sobram
		// 11 números. Cadastro estrangeiro não tem CNPJ: continua separado só pela contagem de números, como sempre (regra 11).
		numeros := `length(regexp_replace(` + doc + `,'\D','','g'))`
		cnpjLetras := `(p.tipo_pessoa IS DISTINCT FROM 'EX' AND ` + db.DocumentoSQL(doc) + ` ~ '^[0-9A-Z]{12}[0-9]{2}$')`
		base := ` WITH v AS (SELECT ` + rateioOrdem + ` rateio_ordem,l.id,l.tipo,l.numero codigo,coalesce(nullif(p.razao_social,''),nullif(p.nome,''),fu.nome,'') entidade,coalesce(l.pessoa_id,l.funcionario_id) eid,
 ` + doc + ` doc,CASE WHEN ` + numeros + `=11 AND NOT ` + cnpjLetras + ` THEN ` + doc + ` END cpf,CASE WHEN ` + numeros + `=14 OR ` + cnpjLetras + ` THEN ` + doc + ` END cnpj,
 l.descricao,l.vencimento venc,l.vencimento::text vencimento,` + data + `::text data,l.competencia::text competencia,l.data_baixa::text confirmacao,
 (CASE ` + st + ` WHEN 'confirmado' THEN 'Confirmado' WHEN 'atrasado' THEN 'Atrasado' ELSE 'Em aberto' END) situacao,
 ` + valorSQL + ` valor,` + totS + ` valor_total,` + totS + ` tot_s,` + realS + ` real_s,` + abertoS + ` aberto_s,` + sg + `*` + total + ` total,` + sg + `*(l.valor_pago - ` + financeiro.PagoComCreditoSQL + `) pago,` + sg + `*` + financeiro.SaldoSQL + ` saldo,s.quitado,
 cc.id centro_id,pc.codigo classificacao,pc.id plano_id,pc.nivel,pc.codigo||' '||pc.nome plano,coalesce(cc.nome,'') centro,fp.nome forma,cb.nome conta,` + sg + `*l.desconto desconto,` + sg + `*l.juros juros,
 ` + taxaBanco + ` taxa_banco,` + taxaOp + ` taxa_operadora,coalesce(l.nfe,'') nfe,coalesce(l.nfse,'') nfse,lj.nome loja` + c.colunasExtras("l") + `
 FROM lancamentos l` + bx + ` JOIN lojas lj ON lj.id=l.loja_id ` + planoJoin + ` JOIN formas_pagamento fp ON fp.id=l.forma_pagamento_id
 JOIN contas_bancarias cb ON cb.id=l.conta_bancaria_id JOIN situacoes_financeiro s ON s.id=l.situacao_id
 LEFT JOIN pessoas p ON p.id=l.pessoa_id LEFT JOIN funcionarios fu ON fu.id=l.funcionario_id LEFT JOIN centros_custo cc ON ` + centroJoin + `
 WHERE ` + strings.Join(b.Onde, " AND ") + `) `

		if agr {
			return agregarContas(ctx, tx, c, base, b.Args, modo)
		}
		var n int
		var tot, pago, aberto, hojeV, atrasado, desc, juros, tBanco, tOp, entradas, saidas, abertoP decimal.Decimal
		err := tx.QueryRow(ctx, base+`SELECT count(*)::int,coalesce(sum(total),0),coalesce(sum(pago),0),
 coalesce(sum(saldo) FILTER (WHERE NOT quitado),0),coalesce(sum(saldo) FILTER (WHERE NOT quitado AND venc=`+hoje+`),0),coalesce(sum(saldo) FILTER (WHERE NOT quitado AND venc<`+hoje+`),0),
 coalesce(sum(desconto) FILTER (WHERE quitado),0),coalesce(sum(juros) FILTER (WHERE quitado),0),coalesce(sum(taxa_banco),0),coalesce(sum(taxa_operadora),0),
 coalesce(sum(real_s) FILTER (WHERE tipo='receber'),0),-coalesce(sum(real_s) FILTER (WHERE tipo='pagar'),0),coalesce(sum(aberto_s),0) FROM v`, b.Args...).
			Scan(&n, &tot, &pago, &aberto, &hojeV, &atrasado, &desc, &juros, &tBanco, &tOp, &entradas, &saidas, &abertoP)
		if err != nil {
			return out, err
		}
		out.Total = n
		if c.Exportar && n > c.Limite {
			return out, nil
		}
		// o texto dos cartões mostra o valor sem sinal; o sinal fica no próprio valor do cartão
		moeda := func(d decimal.Decimal) string { return br.Reais(d.Abs()) }
		card := func(rotulo string, d decimal.Decimal, detalhe string) RelatorioCartao {
			return RelatorioCartao{Rotulo: rotulo, Valor: d.StringFixed(2), Tipo: "dinheiro", Detalhe: detalhe}
		}
		cobrancas := fmt.Sprintf("%d cobranças no período", n)
		if n == 1 {
			cobrancas = "1 cobrança no período"
		}
		if ext {
			var lojas []uuid.UUID
			if c.LojasFiltrar {
				lojas = c.Lojas
			}
			ini := br.DataISOOu(c.F["de"], time.Time{})
			conta := uuid.Nil
			if v := c.F["conta_bancaria_id"]; v != "" {
				id, err := idFiltro("conta_bancaria_id", v)
				if err != nil {
					return out, err
				}
				conta = id
			}
			ant, err := financeiro.SaldoAnteriorContas(ctx, tx, ini, lojas, conta)
			if err != nil {
				return out, err
			}
			inicial, notaAnt := decimal.Zero, "não somado ao saldo"
			if c.F["saldo_anterior"] == "sim" {
				inicial, notaAnt = ant, "somado ao saldo"
			}
			saldo := inicial.Add(entradas).Sub(saidas)
			out.Cartoes = []RelatorioCartao{
				{Rotulo: "Quantidade", Valor: fmt.Sprint(n), Tipo: "numero", Detalhe: "lançamentos no período"},
				card("Entradas", entradas, "créditos"), card("Saídas", saidas.Neg(), "débitos"), card("Saldo anterior", ant, notaAnt),
				card("Saldo", saldo, "saldo final"), card("Saldo previsto", saldo.Add(abertoP), "incluindo projeções"),
			}
			out.TituloLinhas = "Lançamentos"
		} else {
			rotulo, verbo := "A pagar", "Pagar"
			if modo == finReceber {
				rotulo, verbo = "A receber", "Receber"
			}
			totalDet := cobrancas
			if modo == finReceber {
				totalDet += " · Taxas banco " + moeda(tBanco) + " · Taxas operadora " + moeda(tOp)
			}
			out.Cartoes = []RelatorioCartao{
				card(rotulo, aberto, fmt.Sprintf("%s hoje %s · Atrasados %s", verbo, moeda(hojeV), moeda(atrasado))),
				card("Confirmado", pago, "Descontos "+moeda(desc)+" · Juros "+moeda(juros)),
				card("Total", tot, totalDet),
			}
		}
		if c.F["detalhado"] == "nao" && !c.Exportar {
			return out, nil
		}
		dir := c.Direcao()
		// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
		if out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(v) FROM v ORDER BY %s %s NULLS LAST,codigo %s,id%s", c.OrdemSQL, dir, dir, c.SQLJanela()), b.Args); err != nil {
			return out, err
		}
		if modo == finExtrato && !c.Exportar {
			rows, err := tx.Query(ctx, base+`SELECT coalesce(nullif(entidade,''),'(sem entidade)'),count(*)::int,sum(tot_s)::text FROM v GROUP BY eid,entidade
 ORDER BY entidade='',abs(sum(tot_s)) DESC,1 LIMIT 1000`, b.Args...)
			if err != nil {
				return out, err
			}
			defer rows.Close()
			ent := BlocoSaida{Titulo: "Totais por entidade", Colunas: colunasDe([]colunaDef{{"entidade", "Entidade", TipoTexto, "", true, false}, {"quantidade", "Quantidade", TipoNumero, "", true, false}, {"total", "Total", TipoDinheiro, "", true, false}})}
			for rows.Next() {
				var nome, q, t string
				if err := rows.Scan(&nome, &q, &t); err != nil {
					return out, err
				}
				ent.Linhas = append(ent.Linhas, map[string]string{"entidade": nome, "quantidade": q, "total": t})
			}
			if err := rows.Err(); err != nil {
				return out, err
			}
			out.Extras = []BlocoSaida{ent}
		}
		return out, nil
	}
}
