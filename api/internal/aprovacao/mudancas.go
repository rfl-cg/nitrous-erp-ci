// edicao-58: a diferença entre o documento lançado e a alteração pedida, para quem decide ver o que muda. Só conta o que a pessoa escolhe
// (fornecedor ou cliente, produto, quantidade, preço ou custo, desconto e embalagem): nome e unidade que vêm do cadastro não são mudança.
// Os valores de compra são custo: saem marcados, e o moldador (acesso.Moldar) os tira de quem não o vê. O texto do pedido, que vai também
// a canais abertos, não os leva.
package aprovacao

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

type AprovacaoMudancas struct {
	Quem             string                  `json:"quem" doc:"Fornecedor ou cliente como ficaria"`
	Pessoa           *AprovacaoMudancaPessoa `json:"pessoa,omitempty" required:"false" doc:"Troca de fornecedor ou de cliente"`
	Linhas           []AprovacaoMudancaLinha `json:"linhas" doc:"Só as linhas que mudam, todas elas"`
	TotalAntes       string                  `json:"total_antes,omitempty" required:"false" doc:"Só venda"`
	TotalDepois      string                  `json:"total_depois,omitempty" required:"false" doc:"Só venda"`
	CustoTotalAntes  string                  `json:"custo_total_antes,omitempty" required:"false" doc:"Só compra" sensivel:"custo"`
	CustoTotalDepois string                  `json:"custo_total_depois,omitempty" required:"false" doc:"Só compra" sensivel:"custo"`
}

type AprovacaoMudancaPessoa struct {
	Papel string `json:"papel" enum:"fornecedor,cliente"`
	De    string `json:"de"`
	Para  string `json:"para"`
}

type AprovacaoMudancaLinha struct {
	Tipo   string                `json:"tipo" enum:"incluida,removida,alterada"`
	Item   string                `json:"item"`
	Mudou  []string              `json:"mudou,omitempty" required:"false" doc:"Na linha alterada: quantidade, embalagem, custo, preço, desconto"`
	Antes  *AprovacaoMudancaLado `json:"antes,omitempty" required:"false"`
	Depois *AprovacaoMudancaLado `json:"depois,omitempty" required:"false"`
}

type AprovacaoMudancaLado struct {
	Quantidade    string `json:"quantidade"`
	Unidade       string `json:"unidade"`
	PrecoUnit     string `json:"preco_unit,omitempty" required:"false" doc:"Só venda"`
	Desconto      string `json:"desconto,omitempty" required:"false" doc:"Só venda"`
	DescontoTipo  string `json:"desconto_tipo,omitempty" required:"false" doc:"Só venda: valor ou percentual"`
	CustoUnit     string `json:"custo_unit,omitempty" required:"false" doc:"Só compra" sensivel:"custo"`
	CustoDesconto string `json:"custo_desconto,omitempty" required:"false" doc:"Só compra: desconto da linha" sensivel:"custo"`
}

// linhaDoc é uma linha do documento pelo que a pessoa escolhe nela.
type linhaDoc struct {
	item, nome, embalagem, unidade string
	qtd, valor, desconto, fator    decimal.Decimal // fator: unidades por embalagem (1 = na unidade)
	descontoTipo                   string
}

func (l linhaDoc) escolha() string {
	return strings.Join([]string{l.item, l.embalagem, l.fator.String(), l.qtd.String(), l.valor.String(), l.desconto.String(), l.descontoTipo}, "|")
}

// retrato é o documento pelo que a pessoa escolhe: com quem, o quê e quanto.
type retrato struct {
	pessoa uuid.UUID
	total  decimal.Decimal
	linhas []linhaDoc
}

func lerRetrato(ctx context.Context, tx pgx.Tx, tipo Tipo, id uuid.UUID) (retrato, error) {
	var r retrato
	cab := `SELECT coalesce(fornecedor_id, '00000000-0000-0000-0000-000000000000'), total FROM compras WHERE id = $1`
	itens := `SELECT x.item_id::text, coalesce(i.nome, ''), coalesce(x.embalagem_id::text, CASE WHEN x.fator <> 1 THEN 'compra' ELSE '' END),
			coalesce(nullif(x.embalagem_sigla, ''), x.unidade, ''), x.quantidade, x.custo_unit, x.desconto, '', x.fator
		FROM compra_itens x JOIN itens i ON i.id = x.item_id WHERE x.compra_id = $1 ORDER BY x.ordem`
	if tipo == Venda {
		cab = `SELECT coalesce(cliente_id, '00000000-0000-0000-0000-000000000000'), total FROM pedidos WHERE id = $1`
		// a linha em caixa é a que tem fator: a embalagem excluída do cadastro deixa a linha sem o id, ainda em caixas
		itens = `SELECT x.item_id::text, coalesce(i.nome, ''), coalesce(x.embalagem_id::text, CASE WHEN x.embalagem_fator IS NOT NULL THEN 'excluida' ELSE '' END),
				coalesce(nullif(x.embalagem_sigla, ''), x.unidade, ''), coalesce(x.embalagem_qtd, x.quantidade), coalesce(x.embalagem_valor, x.valor_unit),
				x.desconto, coalesce(x.desconto_tipo, ''), coalesce(x.embalagem_fator, 1)
			FROM pedido_itens x JOIN itens i ON i.id = x.item_id WHERE x.pedido_id = $1 AND (NOT x.opcional OR x.opcional_aceito IS TRUE) ORDER BY x.ordem`
	}
	if err := tx.QueryRow(ctx, cab, id).Scan(&r.pessoa, &r.total); err != nil {
		return r, err
	}
	rows, err := tx.Query(ctx, itens, id)
	if err != nil {
		return r, err
	}
	r.linhas, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (linhaDoc, error) {
		var l linhaDoc
		return l, row.Scan(&l.item, &l.nome, &l.embalagem, &l.unidade, &l.qtd, &l.valor, &l.desconto, &l.descontoTipo, &l.fator)
	})
	return r, err
}

// diferencas casa as linhas iguais (a ordem não conta) e devolve só o que sobra: alteradas e incluídas na ordem nova, depois as removidas.
func diferencas(tipo Tipo, antes, depois []linhaDoc) []AprovacaoMudancaLinha {
	sobram := map[string]int{}
	for _, l := range depois {
		sobram[l.escolha()]++
	}
	var velhas []linhaDoc
	iguais := map[string]int{}
	for _, l := range antes {
		if k := l.escolha(); sobram[k] > 0 {
			sobram[k]--
			iguais[k]++
		} else {
			velhas = append(velhas, l)
		}
	}
	var novas []linhaDoc
	for _, l := range depois {
		if k := l.escolha(); iguais[k] > 0 {
			iguais[k]--
		} else {
			novas = append(novas, l)
		}
	}
	// a linha nova é a mudança de uma velha do mesmo produto: primeiro na mesma embalagem
	par := make([]int, len(novas))
	usada := make([]bool, len(velhas))
	for i := range par {
		par[i] = -1
	}
	for _, mesma := range []bool{true, false} {
		for i, n := range novas {
			for j, v := range velhas {
				if par[i] < 0 && !usada[j] && v.item == n.item && (!mesma || v.embalagem == n.embalagem) {
					par[i], usada[j] = j, true
				}
			}
		}
	}
	out := []AprovacaoMudancaLinha{}
	for i, n := range novas {
		if par[i] < 0 {
			out = append(out, AprovacaoMudancaLinha{Tipo: "incluida", Item: n.nome, Depois: lado(tipo, n)})
			continue
		}
		v := velhas[par[i]]
		m := AprovacaoMudancaLinha{Tipo: "alterada", Item: n.nome, Antes: lado(tipo, v), Depois: lado(tipo, n)}
		valor := "custo"
		if tipo == Venda {
			valor = "preço"
		}
		for _, c := range []struct {
			nome  string
			mudou bool
		}{{"quantidade", !v.qtd.Equal(n.qtd)}, {"embalagem", v.embalagem != n.embalagem || !v.fator.Equal(n.fator)}, {valor, !v.valor.Equal(n.valor)},
			{"desconto", !v.desconto.Equal(n.desconto) || v.descontoTipo != n.descontoTipo}} {
			if c.mudou {
				m.Mudou = append(m.Mudou, c.nome)
			}
		}
		if !v.fator.Equal(n.fator) { // a mesma sigla com outro fator: sem ele a troca não se lê
			m.Antes.Unidade, m.Depois.Unidade = comFator(v), comFator(n)
		}
		out = append(out, m)
	}
	for j, v := range velhas {
		if !usada[j] {
			out = append(out, AprovacaoMudancaLinha{Tipo: "removida", Item: v.nome, Antes: lado(tipo, v)})
		}
	}
	return out
}

// comFator escreve a unidade da linha com quantas unidades ela leva («CX com 12»).
func comFator(l linhaDoc) string {
	if l.fator.Equal(decimal.NewFromInt(1)) {
		return l.unidade
	}
	return l.unidade + " com " + br.Virgula(l.fator.String())
}

// dinheiro escreve o valor com 2 casas, ou com todas quando o custo tem mais.
func dinheiro(d decimal.Decimal) string {
	if d.Equal(d.Round(2)) {
		return d.StringFixed(2)
	}
	return d.String()
}

func lado(tipo Tipo, l linhaDoc) *AprovacaoMudancaLado {
	x := &AprovacaoMudancaLado{Quantidade: l.qtd.String(), Unidade: l.unidade}
	if tipo == Venda {
		x.PrecoUnit, x.Desconto, x.DescontoTipo = dinheiro(l.valor), dinheiro(l.desconto), l.descontoTipo
		return x
	}
	x.CustoUnit, x.CustoDesconto = dinheiro(l.valor), dinheiro(l.desconto)
	return x
}

// mudancasEntre monta a diferença; papel é «fornecedor» ou «cliente», de e para os nomes.
func mudancasEntre(tipo Tipo, antes, depois retrato, de, para string) *AprovacaoMudancas {
	m := &AprovacaoMudancas{Quem: para, Linhas: diferencas(tipo, antes.linhas, depois.linhas)}
	papel := "fornecedor"
	if tipo == Venda {
		papel = "cliente"
	}
	if antes.pessoa != depois.pessoa {
		m.Pessoa = &AprovacaoMudancaPessoa{Papel: papel, De: de, Para: para}
	}
	if tipo == Venda {
		m.TotalAntes, m.TotalDepois = antes.total.StringFixed(2), depois.total.StringFixed(2)
	} else {
		m.CustoTotalAntes, m.CustoTotalDepois = antes.total.StringFixed(2), depois.total.StringFixed(2)
	}
	return m
}

// mudancasNoTexto é quantas mudanças o texto do pedido traz por extenso; a tela tem todas.
const mudancasNoTexto = 6

// frases descreve as mudanças sem nenhum valor de compra.
func (m AprovacaoMudancas) frases() string {
	reais := func(v string) string { return br.Reais(num.DecOuZero(v)) }
	var f []string
	if p := m.Pessoa; p != nil {
		f = append(f, fmt.Sprintf("%s %s → %s", p.Papel, p.De, p.Para))
	}
	quanto := func(l *AprovacaoMudancaLado) string {
		if l.PrecoUnit == "" {
			return br.Virgula(l.Quantidade)
		}
		return br.Virgula(l.Quantidade) + " a " + reais(l.PrecoUnit)
	}
	for _, l := range m.Linhas {
		switch l.Tipo {
		case "incluida":
			f = append(f, fmt.Sprintf("%s incluído (%s)", l.Item, quanto(l.Depois)))
		case "removida":
			f = append(f, fmt.Sprintf("%s removido (%s)", l.Item, quanto(l.Antes)))
		default:
			var o []string
			for _, c := range l.Mudou {
				switch c {
				case "quantidade":
					o = append(o, "quantidade "+br.Virgula(l.Antes.Quantidade)+" → "+br.Virgula(l.Depois.Quantidade))
				case "preço":
					o = append(o, "preço "+reais(l.Antes.PrecoUnit)+" → "+reais(l.Depois.PrecoUnit))
				case "embalagem":
					o = append(o, "embalagem "+l.Antes.Unidade+" → "+l.Depois.Unidade)
				default:
					o = append(o, c+" alterado")
				}
			}
			f = append(f, l.Item+": "+strings.Join(o, ", "))
		}
	}
	if n := len(f) - mudancasNoTexto; n > 0 {
		resto := fmt.Sprintf("e mais %d mudanças (todas na tela)", n)
		if n == 1 {
			resto = "e mais 1 mudança (na tela)"
		}
		f = append(f[:mudancasNoTexto], resto)
	}
	if m.TotalAntes != m.TotalDepois {
		f = append(f, "total "+reais(m.TotalAntes)+" → "+reais(m.TotalDepois))
	}
	return strings.Join(f, "; ")
}
