package relatorios

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// "Conta da venda" (LX-02): para onde vai o dinheiro de uma venda. Usa a mesma consulta (sqlSobra) do relatório
// "Sobra por pedido": os totais daqui são exatamente os da linha do relatório.

type ContaVendaEtapa struct {
	ID      string `json:"id" enum:"receita,custo,impostos,comissao,taxas,sobra"`
	Rotulo  string `json:"rotulo"`
	Valor   string `json:"valor" doc:"Em reais, sempre positivo (a margem pode ser negativa)"`
	Pct     string `json:"pct" doc:"% da receita"`
	Detalhe string `json:"detalhe,omitempty"`
}

type ContaVendaImposto struct {
	Nome       string `json:"nome"`
	Percentual string `json:"percentual"`
	Base       string `json:"base" enum:"preco,agregado"`
	Valor      string `json:"valor"`
}

type ContaVendaTaxa struct {
	Forma    string `json:"forma"`
	Valor    string `json:"valor"`
	Parcelas int    `json:"parcelas"`
}

type ContaVendaItem struct {
	Ordem          int        `json:"ordem"`
	Nome           string     `json:"nome"`
	FotoID         *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
	item           uuid.UUID
	Tipo           string   `json:"tipo" enum:"produto,servico"`
	Quantidade     string   `json:"quantidade" doc:"Já sem o que foi devolvido"`
	Receita        string   `json:"receita"`
	Custo          string   `json:"custo" sensivel:"custo"`
	CustoUnit      string   `json:"custo_unit" sensivel:"custo"`
	Impostos       string   `json:"impostos"`
	Comissao       string   `json:"comissao" sensivel:"comissao"`
	Taxas          string   `json:"taxas"`
	Sobra          string   `json:"sobra"`
	Margem         string   `json:"margem" doc:"% da receita do item" sensivel:"custo"`
	PrecoPraticado string   `json:"preco_praticado" doc:"Receita por unidade"`
	MinimoSemPrej  string   `json:"minimo_sem_prejuizo,omitempty" doc:"Preço unitário em que a margem do item é zero (custo, impostos da loja e comissão; sem as taxas)"`
	Selos          []string `json:"selos" doc:"sem_custo, custo_estimado, prejuizo"`
}

type ContaVenda struct {
	PedidoID  uuid.UUID           `json:"pedido_id"`
	Numero    int64               `json:"numero"`
	Data      string              `json:"data"`
	Cliente   string              `json:"cliente"`
	Vendedor  string              `json:"vendedor"`
	Loja      string              `json:"loja"`
	Situacao  string              `json:"situacao"`
	Receita   string              `json:"receita"`
	Custo     string              `json:"custo" sensivel:"custo"`
	Impostos  string              `json:"impostos"`
	Comissao  string              `json:"comissao" sensivel:"comissao"`
	Taxas     string              `json:"taxas"`
	Sobra     string              `json:"sobra"`
	Margem    string              `json:"margem" doc:"Margem em % da receita" sensivel:"custo"`
	Frete     string              `json:"frete" doc:"Frete cobrado: repassado, fora da receita"`
	Descontos string              `json:"descontos"`
	Selos     []string            `json:"selos" doc:"sem_custo, custo_estimado, prejuizo"`
	Etapas    []ContaVendaEtapa   `json:"etapas" doc:"A cascata: receita, depois suas deduções, até a margem"`
	Aliquotas []ContaVendaImposto `json:"aliquotas"`
	Formas    []ContaVendaTaxa    `json:"formas"`
	Itens     []ContaVendaItem    `json:"itens"`
	Aviso     string              `json:"aviso,omitempty"`
}

// ratear divide total entre pesos arredondando por acumulado: a soma das partes fecha exatamente com o total.
// Não troca por num.RatearAcumulado: sem peso positivo ou com total negativo a conta devolve o total na última linha (o helper devolve
// zeros), e a cascata da conta da venda depende disso (PENDENCIAS.md, OE-22).
func ratear(total decimal.Decimal, pesos []decimal.Decimal) []decimal.Decimal {
	out := make([]decimal.Decimal, len(pesos))
	soma := decimal.Zero
	for _, p := range pesos {
		soma = soma.Add(p)
	}
	if len(pesos) == 0 {
		return out
	}
	if !soma.IsPositive() {
		out[len(out)-1] = total
		return out
	}
	acum, anterior := decimal.Zero, decimal.Zero
	for i, p := range pesos {
		acum = acum.Add(p)
		atual := total.Mul(acum).Div(soma).Round(2)
		out[i] = atual.Sub(anterior)
		anterior = atual
	}
	return out
}

func pctDe(parte, todo decimal.Decimal) string {
	if !todo.IsPositive() {
		return "0.00"
	}
	return parte.Mul(decimal.NewFromInt(100)).Div(todo).Round(2).StringFixed(2)
}

func selos(sem, est, prej bool) []string {
	s := []string{}
	if prej {
		s = append(s, "prejuizo")
	}
	if sem {
		s = append(s, "sem_custo")
	}
	if est {
		s = append(s, "custo_estimado")
	}
	return s
}

// ContaDaVenda monta a conta de uma venda. Exige ver a venda e ver custos (como o relatório).
func (s *Service) ContaDaVenda(ctx context.Context, id uuid.UUID) (ContaVenda, error) {
	var out ContaVenda
	if err := perms.Require(ctx, "vendas.vendas.ver"); err != nil {
		return out, err
	}
	if err := perms.Require(ctx, PermCustos); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		var lanca bool
		err := tx.QueryRow(ctx, `SELECT p.loja_id, s.lanca_financeiro FROM pedidos p JOIN situacoes_pedido s ON s.id=p.situacao_venda_id WHERE p.id=$1 AND p.etapa='venda' AND p.deleted_at IS NULL`, id).Scan(&loja, &lanca)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Venda")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		base := sqlSobra("p.id = $1 AND p.etapa='venda' AND p.deleted_at IS NULL")
		var receita, custo, impostos, comissao, taxas, sobra, frete, descontos, margem decimal.Decimal
		var sem, est, prej bool
		out.PedidoID = id
		err = tx.QueryRow(ctx, base+`SELECT numero,data,cliente,vendedor,loja,situacao,receita,custo,impostos,comissao,taxas,sobra,frete,descontos,margem,sem_custo,estimado,prejuizo FROM v`, id).
			Scan(&out.Numero, &out.Data, &out.Cliente, &out.Vendedor, &out.Loja, &out.Situacao, &receita, &custo, &impostos, &comissao, &taxas, &sobra, &frete, &descontos, &margem, &sem, &est, &prej)
		if err != nil {
			return err
		}
		aliq, err := lerAliquotas(ctx, tx, loja)
		if err != nil {
			return err
		}
		type lin struct {
			ordem                 int
			item                  uuid.UUID
			nome, tipo            string
			qtd, qtdLiq           decimal.Decimal
			rec, cmv, com, cu, cp decimal.Decimal
			sem, est              bool
		}
		rows, err := tx.Query(ctx, base+`SELECT ordem,item_id,nome,tipo,quantidade,qtd_liq,rec,cmv,com,cu,com_pct,sem_custo,estimado FROM lc ORDER BY ordem`, id)
		if err != nil {
			return err
		}
		var ls []lin
		for rows.Next() {
			var l lin
			if err := rows.Scan(&l.ordem, &l.item, &l.nome, &l.tipo, &l.qtd, &l.qtdLiq, &l.rec, &l.cmv, &l.com, &l.cu, &l.cp, &l.sem, &l.est); err != nil {
				rows.Close()
				return err
			}
			ls = append(ls, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		// Impostos por alíquota (mesmo arredondamento da consulta) e o peso de cada linha no imposto.
		agregado := decimal.Zero
		recTotal := decimal.Zero
		for _, l := range ls {
			agregado = agregado.Add(decimal.Max(l.rec.Sub(l.cmv), decimal.Zero))
			recTotal = recTotal.Add(l.rec)
		}
		hundred := decimal.NewFromInt(100)
		out.Aliquotas = []ContaVendaImposto{}
		pp, pa := decimal.Zero, decimal.Zero
		for _, a := range aliq {
			p := num.DecOuZero(a.Percentual)
			b := recTotal
			if a.Base == "agregado" {
				b = agregado
				pa = pa.Add(p)
			} else {
				pp = pp.Add(p)
			}
			out.Aliquotas = append(out.Aliquotas, ContaVendaImposto{Nome: a.Nome, Percentual: p.StringFixed(2), Base: a.Base, Valor: b.Mul(p).Div(hundred).Round(2).StringFixed(2)})
		}
		pesoImp := make([]decimal.Decimal, len(ls))
		pesoRec := make([]decimal.Decimal, len(ls))
		pesoCmv := make([]decimal.Decimal, len(ls))
		pesoCom := make([]decimal.Decimal, len(ls))
		for i, l := range ls {
			pesoRec[i], pesoCmv[i], pesoCom[i] = l.rec, l.cmv, l.com
			pesoImp[i] = l.rec.Mul(pp).Add(decimal.Max(l.rec.Sub(l.cmv), decimal.Zero).Mul(pa))
		}
		rRec, rCmv, rCom := ratear(receita, pesoRec), ratear(custo, pesoCmv), ratear(comissao, pesoCom)
		rImp, rTax := ratear(impostos, pesoImp), ratear(taxas, pesoRec)
		out.Itens = []ContaVendaItem{}
		for i, l := range ls {
			sob := rRec[i].Sub(rCmv[i]).Sub(rImp[i]).Sub(rCom[i]).Sub(rTax[i])
			it := ContaVendaItem{Ordem: l.ordem, item: l.item, Nome: l.nome, Tipo: l.tipo, Quantidade: l.qtdLiq.String(), Receita: num.S2(rRec[i]), Custo: num.S2(rCmv[i]), CustoUnit: l.cu.Round(4).String(),
				Impostos: num.S2(rImp[i]), Comissao: num.S2(rCom[i]), Taxas: num.S2(rTax[i]), Sobra: num.S2(sob), Margem: pctDe(sob, rRec[i]), PrecoPraticado: "0.00",
				Selos: selos(l.sem, l.est, sob.IsNegative())}
			if l.qtdLiq.IsPositive() {
				it.PrecoPraticado = l.rec.Div(l.qtdLiq).Round(2).StringFixed(2)
				// preço em que a sobra é zero (a mesma conta da simulação por item)
				if min, ok := precoParaMargem(l.cu, pp.Add(l.cp), pa, decimal.Zero); ok {
					it.MinimoSemPrej = min.RoundCeil(2).StringFixed(2)
				}
			}
			out.Itens = append(out.Itens, it)
		}
		if err := anexo.PreencherFotos(ctx, tx, out.Itens, func(x *ContaVendaItem) (uuid.UUID, **uuid.UUID) { return x.item, &x.FotoID }); err != nil {
			return err
		}
		// Taxas por forma de pagamento.
		out.Formas = []ContaVendaTaxa{}
		fr, err := tx.Query(ctx, `SELECT coalesce(fp.nome,'Forma não informada'),count(*)::int,sum(round(pp.valor*coalesce(fp.taxa_operadora,0)/100,2)+coalesce(fp.taxa_banco,0))
			FROM pedido_parcelas pp LEFT JOIN formas_pagamento fp ON fp.id=pp.forma_id WHERE pp.pedido_id=$1 GROUP BY fp.nome ORDER BY 3 DESC,1`, id)
		if err != nil {
			return err
		}
		for fr.Next() {
			var t ContaVendaTaxa
			var v decimal.Decimal
			if err := fr.Scan(&t.Forma, &t.Parcelas, &v); err != nil {
				fr.Close()
				return err
			}
			t.Valor = num.S2(v)
			out.Formas = append(out.Formas, t)
		}
		fr.Close()
		if err := fr.Err(); err != nil {
			return err
		}
		out.Receita, out.Custo, out.Impostos, out.Comissao, out.Taxas, out.Sobra = num.S2(receita), num.S2(custo), num.S2(impostos), num.S2(comissao), num.S2(taxas), num.S2(sobra)
		out.Margem, out.Frete, out.Descontos = margem.StringFixed(2), num.S2(frete), num.S2(descontos)
		out.Selos = selos(sem, est, prej)
		detalheTaxas := "Operadora e banco, por parcela"
		if frete.IsPositive() {
			detalheTaxas += ". Calculadas sobre o valor das parcelas, que inclui o frete cobrado (o frete fica fora da receita)"
		}
		out.Etapas = []ContaVendaEtapa{
			{ID: "receita", Rotulo: "Receita da venda", Valor: out.Receita, Pct: "100.00", Detalhe: "Total sem o frete, já com descontos e devoluções"},
			{ID: "custo", Rotulo: "Custo dos itens", Valor: out.Custo, Pct: pctDe(custo, receita), Detalhe: "Custo travado na venda"},
			{ID: "impostos", Rotulo: "Impostos da loja", Valor: out.Impostos, Pct: pctDe(impostos, receita), Detalhe: "Estimativa pelas alíquotas da loja"},
			{ID: "comissao", Rotulo: "Comissão", Valor: out.Comissao, Pct: pctDe(comissao, receita), Detalhe: "Percentual do item ou do vendedor"},
			{ID: "taxas", Rotulo: "Taxas de pagamento", Valor: out.Taxas, Pct: pctDe(taxas, receita), Detalhe: detalheTaxas},
			{ID: "sobra", Rotulo: "Margem", Valor: out.Sobra, Pct: out.Margem},
		}
		if len(aliq) == 0 {
			out.Aviso = "Esta loja não tem alíquotas de imposto cadastradas: a margem está calculada sem imposto."
		}
		if !lanca {
			if out.Aviso != "" {
				out.Aviso += " "
			}
			out.Aviso += "Esta venda não entra no relatório Margem por pedido: a situação " + out.Situacao + " não lança financeiro."
		}
		return nil
	})
	return out, err
}
