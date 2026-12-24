package painel

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/relatorios"
)

func (s *Service) resumoFin(c *contexto, de, ate string) (financeiro.ResumoFinanceiro, error) {
	return s.fin.ResumoEscopo(c.ctx, de, ate, c.esc())
}

func runKPIFinanceiro(s *Service, c *contexto) (any, error) {
	de, ate := c.de, c.ate
	if c.def.Tipo == "kpi_atraso" {
		de, ate = "2000-01-01", "2099-12-31"
	}
	r, err := s.resumoFin(c, de, ate)
	if err != nil {
		return nil, err
	}
	pick := func(r financeiro.ResumoFinanceiro) decimal.Decimal {
		switch c.def.Tipo {
		case "kpi_receber":
			return num.DecOuZero(r.Receber.Aberto)
		case "kpi_pagar":
			return num.DecOuZero(r.Pagar.Aberto)
		case "kpi_saldo_contas":
			return num.DecOuZero(r.SaldoContas)
		}
		return num.DecOuZero(r.Receber.Vencido)
	}
	v := pick(r)
	k := PainelKPI{Formato: "dinheiro", Valor: s2(v)}
	switch c.def.Tipo {
	case "kpi_receber":
		k.Detalhe = "R$ " + br.Moeda(r.Receber.Vencido) + " vencido"
	case "kpi_pagar":
		k.Detalhe = "R$ " + br.Moeda(r.Pagar.AVencer) + " a vencer"
	case "kpi_atraso":
		k.Detalhe = "Saldo vencido de todo o histórico"
	}
	if c.cmpDe != "" && c.def.Periodo {
		a, err := s.resumoFin(c, c.cmpDe, c.cmpAte)
		if err != nil {
			return nil, err
		}
		av := pick(a)
		k.Anterior, k.VariacaoPct = s2(av), variacao(v, av)
	}
	return k, nil
}

func runCapitalGiro(s *Service, c *contexto) (any, error) {
	ids := []uuid.UUID{}
	nomes := []string{}
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(c.ctx, `SELECT id,nome FROM lojas WHERE ativo AND (NOT $1::boolean OR id = ANY($2::uuid[])) ORDER BY nome,id`, c.filtrar, c.lojas)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var nome string
			if err := rows.Scan(&id, &nome); err != nil {
				return err
			}
			ids = append(ids, id)
			nomes = append(nomes, nome)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	if len(nomes) == 0 {
		nomes = append(nomes, "Nenhuma loja ativa")
	}
	r, err := s.fin.ResumoAtualEscopo(c.ctx, &financeiro.EscopoLojas{IDs: ids, Filtrar: true})
	if err != nil {
		return nil, err
	}
	estoque, err := s.est.ValorEstoque(c.ctx, ids, true)
	if err != nil {
		return nil, err
	}
	valorEstoque := estoque.Valor.Round(2)
	detalheEstoque := "Custo médio da loja · " + texto.Plural(int(estoque.Itens), "item", "itens")
	if estoque.CustoCadastro > 0 {
		detalheEstoque += fmt.Sprintf(" · %d com custo do cadastro", estoque.CustoCadastro)
	}
	caixa, receber, pagar := num.DecOuZero(r.SaldoContas), num.DecOuZero(r.Receber.Aberto), num.DecOuZero(r.Pagar.Aberto)
	return PainelKPI{
		Formato: "dinheiro", Valor: s2(caixa.Add(receber).Add(valorEstoque).Sub(pagar)),
		Detalhe: "Saldos de hoje · " + strings.Join(nomes, ", "),
		Componentes: []PainelComponenteKPI{
			{Rotulo: "Caixa", Valor: s2(caixa), Rota: "/financeiro/auxiliares?aba=contas", Detalhe: "Saldo de " + texto.Plural(len(r.Contas), "conta", "contas")},
			{Rotulo: "+ Contas a receber", Valor: s2(receber), Rota: "/financeiro/contas-a-receber", Detalhe: detalheTitulosAbertos(r.Receber.QuantidadeAberto, r.Receber.Vencido)},
			{Rotulo: "+ Estoque a custo", Valor: s2(valorEstoque), Rota: "/estoque/custos", Detalhe: detalheEstoque},
			{Rotulo: "− Contas a pagar", Valor: s2(pagar), Rota: "/financeiro/contas-a-pagar", Detalhe: detalheTitulosAbertos(r.Pagar.QuantidadeAberto, r.Pagar.Vencido)},
		},
	}, nil
}

func runSaldoConta(s *Service, c *contexto) (any, error) {
	de, ate := mesAtual()
	r, err := s.resumoFin(c, de, ate)
	if err != nil {
		return nil, err
	}
	out := PainelRanking{Formato: "dinheiro", Itens: []PainelItemRanking{}, Total: s2(num.DecOuZero(r.SaldoContas))}
	for _, ct := range r.Contas {
		out.Itens = append(out.Itens, PainelItemRanking{ID: ct.ID.String(), Rotulo: ct.Nome, Valor: s2(num.DecOuZero(ct.Saldo))})
	}
	return out, nil
}

func runContasVencer(s *Service, c *contexto) (any, error) {
	lado := c.opt("lado", "receber")
	if lado != "receber" && lado != "pagar" {
		return nil, apperr.Invalid(map[string]string{"lado": "Use receber ou pagar."})
	}
	itens, total, soma, err := s.fin.ContasEmAberto(c.ctx, lado, c.opt("aba", "vencidas"), c.esc(), topo(c))
	if err != nil {
		return nil, err
	}
	out := PainelLista{Itens: []PainelItemLista{}, Total: total, Soma: soma}
	for _, it := range itens {
		out.Itens = append(out.Itens, PainelItemLista{ID: it.ID.String(), Titulo: it.Descricao, Subtitulo: it.Pessoa, Valor: it.Saldo, Data: it.Vencimento})
	}
	return out, nil
}

func runFluxo(s *Service, c *contexto) (any, error) {
	n, _ := strconv.Atoi(c.opt("horizonte", "30"))
	if n <= 0 {
		n = 30
	}
	de := hoje()
	ate := de.AddDate(0, 0, n-1)
	f, err := s.fin.FluxoEscopo(c.ctx, financeiro.FiltroFluxo{Relatorio: "diario", De: de.Format("2006-01-02"), Ate: ate.Format("2006-01-02"), IncluirSaldoAnterior: true}, c.esc())
	if err != nil {
		return nil, err
	}
	out := PainelFluxo{SaldoInicial: s2(num.DecOuZero(f.Cartoes.SaldoAnterior)), Dias: []PainelDiaFluxo{}}
	for _, d := range f.Dias {
		out.Dias = append(out.Dias, PainelDiaFluxo{Data: d.Data, Entradas: s2(num.DecOuZero(d.Recebimentos)), Saidas: s2(num.DecOuZero(d.Pagamentos)), Saldo: s2(num.DecOuZero(d.Saldo))})
	}
	return out, nil
}

// Boletos por situação, por vencimento no período: pagos; vencidos (abertos com vencimento passado); em remessa (já
// enviados ao banco); a vencer (ainda não enviados). Cancelados, protestados e rejeitados ficam de fora.
func runBoletos(s *Service, c *contexto) (any, error) {
	out := PainelRanking{Formato: "numero", Itens: []PainelItemRanking{}}
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		var lojas []uuid.UUID
		if c.filtrar {
			lojas = c.lojas
			if lojas == nil {
				lojas = []uuid.UUID{}
			}
		}
		h := br.Hoje()
		rows, err := tx.Query(c.ctx, `SELECT cat, count(*)::int, coalesce(sum(valor),0)::text FROM (
			SELECT valor, CASE WHEN situacao = 'pago' THEN 'pagos'
				WHEN vencimento < $4::date THEN 'vencidos' WHEN situacao = 'enviado' THEN 'remessa' ELSE 'a_vencer' END cat
			FROM boletos WHERE situacao IN ('nao_enviado','enviado','pago') AND vencimento BETWEEN $1::date AND $2::date
				AND ($3::uuid[] IS NULL OR loja_id = ANY($3))) x GROUP BY cat`, c.de, c.ate, lojas, h)
		if err != nil {
			return err
		}
		defer rows.Close()
		por := map[string]PainelItemRanking{}
		for rows.Next() {
			var cat, v string
			var n int
			if err := rows.Scan(&cat, &n, &v); err != nil {
				return err
			}
			por[cat] = PainelItemRanking{Valor: strconv.Itoa(n), Secundario: s2(num.DecOuZero(v))}
		}
		for _, cat := range [][2]string{{"a_vencer", "A vencer"}, {"vencidos", "Vencidos"}, {"remessa", "Em remessa"}, {"pagos", "Pagos"}} {
			it := por[cat[0]]
			if it.Valor == "" {
				it = PainelItemRanking{Valor: "0", Secundario: "0.00"}
			}
			it.ID, it.Rotulo = cat[0], cat[1]
			out.Itens = append(out.Itens, it)
		}
		return rows.Err()
	})
	return out, err
}

// runAging mostra as faixas do aging (a mesma conta do relatório Aging a receber e a pagar), sem as linhas por cliente.
func runAging(s *Service, c *contexto) (any, error) {
	lado := c.opt("lado", "receber")
	out := PainelRanking{Formato: "dinheiro", Itens: []PainelItemRanking{}}
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		r, err := s.rel.AgingEmTx(c.ctx, tx, relatorios.AgingEntrada{Lado: lado, Criterio: c.opt("criterio", "vencimento"), Limite: 1}, c.lojas, c.filtrar)
		if err != nil {
			return err
		}
		for i, f := range r.Faixas {
			rotulo := f.Faixa + " dias"
			if i == 0 {
				rotulo = f.Faixa
			}
			out.Itens = append(out.Itens, PainelItemRanking{ID: fmt.Sprintf("f%d", i), Rotulo: rotulo, Valor: f.Valor, Secundario: fmt.Sprintf("%s%% · %d", f.Percentual, f.Titulos)})
		}
		out.Total = r.Total
		return nil
	})
	return out, err
}

// Despesas recorrentes (LX-14e): o ranking (referência: o fim do período do painel) e o aviso (fora do padrão no período) saem do
// mesmo cálculo dos relatórios (relatorios.ResumoDespesas), lendo as despesas uma vez só.
func runDespesasRecorrentes(s *Service, c *contexto) (any, error) {
	out := PainelRanking{Formato: "dinheiro", Itens: []PainelItemRanking{}}
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		r, err := s.rel.ResumoDespesas(c.ctx, tx, c.de, c.ate, c.lojas, c.filtrar, topo(c))
		if err != nil {
			return err
		}
		for _, l := range r.Recorrentes {
			out.Itens = append(out.Itens, PainelItemRanking{Rotulo: l.Fornecedor, Valor: l.MediaMensal, Secundario: fmt.Sprintf("%d/6 meses · próxima %s", l.Meses, dataBR(l.ProximaData))})
		}
		switch r.ForaPadrao {
		case 0:
		case 1:
			out.Aviso = "1 despesa fora do padrão no período"
		default:
			out.Aviso = strconv.Itoa(r.ForaPadrao) + " despesas fora do padrão no período"
		}
		return nil
	})
	return out, err
}

// detalheTitulosAbertos: «1 título em aberto · R$ 0,00 vencidos», «4 títulos em aberto · R$ 10,00 vencidos».
func detalheTitulosAbertos(abertos int, vencido string) string {
	return fmt.Sprintf("%s · R$ %s vencidos", texto.Plural(abertos, "título em aberto", "títulos em aberto"), br.Moeda(vencido))
}

// dataBR escreve AAAA-MM-DD como dd/mm.
func dataBR(iso string) string {
	if len(iso) != 10 {
		return iso
	}
	return iso[8:10] + "/" + iso[5:7]
}
