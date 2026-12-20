package vendas

import (
	"context"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Permissões do relatório: quem só tem "ver" enxerga apenas a própria comissão (pelo funcionário ligado ao
// usuário); "todos" mostra todos os vendedores (gerente).
const (
	permComissoes      = "vendas.comissoes.ver"
	permComissoesTodos = "vendas.comissoes.todos"
)

type FiltroComissoes struct {
	De         string `query:"de" doc:"Primeiro dia (AAAA-MM-DD). Padrão: início do mês atual"`
	Ate        string `query:"ate" doc:"Último dia (AAAA-MM-DD). Padrão: fim do mês atual"`
	VendedorID string `query:"vendedor_id" doc:"Só um vendedor (funcionário). Quem não vê todos só enxerga o próprio"`
	LojaID     string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
}

type ComissaoVenda struct {
	PedidoID    uuid.UUID `json:"pedido_id"`
	NumeroVenda int64     `json:"numero_venda"`
	Data        string    `json:"data" doc:"Data da venda"`
	LojaNome    string    `json:"loja_nome"`
	ClienteNome string    `json:"cliente_nome"`
	Total       string    `json:"total" doc:"Total da venda (já com desconto e frete)"`
	Recebido    string    `json:"recebido" doc:"Só 'ao receber': o que entrou nas baixas do período. Em 'integral' repete o total"`
	Base        string    `json:"base" doc:"Valor sobre o qual a comissão é calculada: integral = total; ao receber = total × (recebido do período ÷ valor lançado no financeiro)"`
	Comissao    string    `json:"comissao" sensivel:"comissao"`
}

// ComissaoDevolucao é a parte da comissão que volta quando uma venda do vendedor tem itens devolvidos no período.
type ComissaoDevolucao struct {
	DevolucaoID uuid.UUID `json:"devolucao_id"`
	Codigo      int64     `json:"codigo" doc:"Número da devolução"`
	Tipo        string    `json:"tipo" enum:"devolucao,troca"`
	Data        string    `json:"data" doc:"Data da devolução"`
	PedidoID    uuid.UUID `json:"pedido_id"`
	NumeroVenda int64     `json:"numero_venda"`
	LojaNome    string    `json:"loja_nome"`
	ClienteNome string    `json:"cliente_nome"`
	Valor       string    `json:"valor" doc:"Valor devolvido"`
	Base        string    `json:"base" doc:"Acerto da base no evento (em regra negativo). Integral = o valor devolvido; ao receber = a base é recalculada: o que restou da venda × a nova fração (recebido ÷ valor lançado menos o abatido por devoluções), menos o que já estava liberado"`
	Comissao    string    `json:"comissao" doc:"Acerto da comissão no evento (em regra negativo; positivo se o abatimento libera mais do que os itens devolvidos levam embora)" sensivel:"comissao"`
}

type ComissaoVendedor struct {
	VendedorID uuid.UUID           `json:"vendedor_id"`
	Nome       string              `json:"nome"`
	Percentual string              `json:"percentual" doc:"Comissão (%) do cadastro do funcionário"`
	Liberacao  string              `json:"liberacao" enum:"integral,parcial" doc:"integral = nasce com a venda concretizada; parcial (ao receber) = proporcional ao que foi recebido no período"`
	Base       string              `json:"base" doc:"Base líquida: vendas menos devoluções"`
	Comissao   string              `json:"comissao" doc:"Comissão líquida: vendas menos devoluções" sensivel:"comissao"`
	Abatido    string              `json:"abatido" doc:"Parte da comissão abatida por devoluções (positiva)"`
	Vendas     []ComissaoVenda     `json:"vendas"`
	Devolucoes []ComissaoDevolucao `json:"devolucoes"`
}

type RelatorioComissoes struct {
	De            string             `json:"de"`
	Ate           string             `json:"ate"`
	Vendedores    []ComissaoVendedor `json:"vendedores"`
	QtdVendas     int                `json:"qtd_vendas"`
	QtdDevolucoes int                `json:"qtd_devolucoes"`
	TotalBase     string             `json:"total_base"`
	TotalAbatido  string             `json:"total_abatido"`
	TotalComissao string             `json:"total_comissao" sensivel:"comissao"`
}

// Comissoes monta o relatório do período. "Venda concretizada" é a de situação que lança o financeiro (a mesma
// regra do cadastro: "integral, assim que for gerado o financeiro"). A liberação "ao receber" proporciona a base
// pelas baixas (não estornadas) dos lançamentos a receber da venda dentro do período. Devoluções (3.3) feitas no
// período abatem a comissão da parte devolvida, em linha própria negativa na data da devolução (assim os períodos
// continuam somando certo); no "ao receber" a comissão acumulada é recalculada no dia da devolução (ver apuracaoComissao).
func (s *Service) Comissoes(ctx context.Context, fl FiltroComissoes) (RelatorioComissoes, error) {
	out := RelatorioComissoes{Vendedores: []ComissaoVendedor{}}
	if err := perms.Require(ctx, permComissoes+"|"+permComissoesTodos); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = ComissoesTx(ctx, tx, fl)
		return err
	})
	return out, err
}

// ComissoesTx permite reutilizar as regras de Vendas na mesma transacao sob RLS.
// LinhaComissao detalha os eventos calculados pelo motor, sem alterar o contrato V-06.
type LinhaComissao struct {
	Evento                                              string
	Pendente                                            bool
	PedidoID, ItemID                                    uuid.UUID
	Vendedor, Produto, Tipo, Data, Regra, Loja, Cliente string
	Numero                                              int64
	Quantidade, Base, Comissao, Recebido, Percentual    string
}

func ComissoesTx(ctx context.Context, tx pgx.Tx, fl FiltroComissoes) (RelatorioComissoes, error) {
	return comissoesTx(ctx, tx, fl, nil)
}

// ComissoesDetalhadasTx compartilha a transação RLS e todos os cálculos de V-06.
func ComissoesDetalhadasTx(ctx context.Context, tx pgx.Tx, fl FiltroComissoes, incluirFrete ...bool) (RelatorioComissoes, []LinhaComissao, error) {
	linhas := []LinhaComissao{}
	out, err := comissoesTx(ctx, tx, fl, &linhas, incluirFrete...)
	return out, linhas, err
}

func comissoesTx(ctx context.Context, tx pgx.Tx, fl FiltroComissoes, detalhes *[]LinhaComissao, incluirFrete ...bool) (RelatorioComissoes, error) {
	out := RelatorioComissoes{Vendedores: []ComissaoVendedor{}}
	if err := perms.Require(ctx, permComissoes+"|"+permComissoesTodos); err != nil {
		return out, err
	}
	f := apperr.Fields{}
	hoje := br.HojeData()
	de := br.InicioMesEm(hoje, time.UTC)
	ate := br.FimMes(de)
	if d := num.Data(f, "de", fl.De, false); d != nil {
		de = *d
	}
	if a := num.Data(f, "ate", fl.Ate, false); a != nil {
		ate = *a
	}
	if f.Err() == nil && ate.Before(de) {
		f.Add("ate", "A data final não pode ser anterior à inicial.")
	}
	var vendedor *uuid.UUID
	if fl.VendedorID != "" {
		id, err := uuid.Parse(fl.VendedorID)
		if err != nil {
			f.Add("vendedor_id", "Vendedor inválido.")
		}
		vendedor = &id
	}
	if _, err := uuid.Parse(fl.LojaID); err != nil && fl.LojaID != "" && fl.LojaID != "todas" {
		f.Add("loja_id", "Loja inválida.")
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	out.De, out.Ate = de.Format("2006-01-02"), ate.Format("2006-01-02")

	err := func() error {
		pred, err := acesso.Escopo(ctx, tx, acesso.DomComissoes, acesso.OpVer)
		if err != nil {
			return err
		}
		vendedores, err := pred.VendedoresVisiveis(vendedor, "Seu usuário não está ligado a um funcionário, então não há comissão para mostrar.", "Você só pode ver a sua própria comissão.")
		if err != nil {
			return err
		}
		if vendedor != nil {
			if err := confere(ctx, tx, f, "vendedor_id", "funcionarios", *vendedor); err != nil {
				return err
			}
		}
		lojas, filtrar, err := perms.FiltroLojas(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		if filtrar {
			if err := confere(ctx, tx, f, "loja_id", "lojas", lojas...); err != nil {
				return err
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		// PERF-02: cada venda lida custa várias consultas, então só entram as que podem aparecer no período: vendida nele, com
		// baixa nele ou com devolução nele ($5 = início). As demais não geram linha nenhuma. Os eventos anteriores das que
		// entram continuam sendo lidos por inteiro (eventosComissao), então os valores não mudam.
		rows, err := tx.Query(ctx, `SELECT p.id, f.id, f.nome, coalesce(f.comissao_pct,0), f.comissao_liberacao
          FROM pedidos p JOIN situacoes_pedido s ON s.id=p.situacao_venda_id
          JOIN funcionarios f ON f.id=p.vendedor_id
          WHERE p.etapa='venda' AND p.deleted_at IS NULL AND s.lanca_financeiro AND NOT p.importado
            AND ($1::uuid[] IS NULL OR p.vendedor_id = ANY($1)) AND (NOT $2 OR p.loja_id = ANY($3))
            AND (coalesce(p.data_venda,p.created_at::date) <= $4)
            AND (coalesce(p.data_venda,p.created_at::date) >= $5
              OR p.id IN (SELECT x.origem_id FROM lancamento_baixas b JOIN lancamentos x ON x.id=b.lancamento_id
                  WHERE x.origem='venda' AND x.tipo='receber' AND x.deleted_at IS NULL AND x.cancelado_em IS NULL
                    AND b.estornada_em IS NULL AND b.data BETWEEN $5 AND $4)
              OR p.id IN (SELECT d.pedido_id FROM devolucoes d WHERE d.situacao='concluida' AND d.created_at::date BETWEEN $5 AND $4))
          ORDER BY f.nome,p.data_venda,p.id`, vendedores, filtrar, lojas, ate, de)
		if err != nil {
			return err
		}
		type vendaComissao struct {
			id, vendedor uuid.UUID
			nome, modo   string
			pct          decimal.Decimal
		}
		vendas := []vendaComissao{}
		for rows.Next() {
			var v vendaComissao
			if err := rows.Scan(&v.id, &v.vendedor, &v.nome, &v.pct, &v.modo); err != nil {
				rows.Close()
				return err
			}
			vendas = append(vendas, v)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		acc := newAcumuladorComissoes()
		// Percentual do item (nil = vale o do vendedor), lido uma vez por item no relatório: os mesmos itens se repetem nas vendas.
		pctItem := map[uuid.UUID]*decimal.Decimal{}
		for _, v := range vendas {
			p, err := obterPedidoEscopo(ctx, tx, v.id, false, false) // PERM-05: o corte é o da permissão de comissões (acima), não o escopo de vendas
			if err != nil {
				return err
			}
			p.ClienteNome = ""
			if p.ClienteID != nil {
				if p.ClienteNome, _, err = db.NomeDeComExcluidos(ctx, tx, "pessoas", *p.ClienteID); err != nil {
					return err
				}
			}
			linhas, _, err := linhasDevolviveis(ctx, tx, p)
			if err != nil {
				return err
			}
			// O frete do relatório é opcional; V-06 conserva seu cálculo sem frete.
			// As devoluções estornam o frete na mesma proporção do rateio de cada item.
			var escalaFrete map[int]decimal.Decimal
			if len(incluirFrete) > 0 && incluirFrete[0] {
				frete := num.DecOuZero(p.Frete)
				total := decimal.Zero
				for _, l := range linhas {
					total = total.Add(l.liquido)
				}
				acumulado, rateado := decimal.Zero, decimal.Zero
				escalaFrete = map[int]decimal.Decimal{}
				for i := range linhas {
					antigo := linhas[i].liquido
					acumulado = acumulado.Add(linhas[i].liquido)
					parcela := decimal.Zero
					if total.IsPositive() {
						parcela = acumulado.Mul(frete).Div(total).Round(2)
					}
					linhas[i].liquido = linhas[i].liquido.Add(parcela.Sub(rateado))
					rateado = parcela
					if antigo.IsPositive() {
						escalaFrete[linhas[i].ordem] = linhas[i].liquido.Div(antigo)
					}
				}
			}
			taxas := map[int]decimal.Decimal{}
			baseTotal, comTotal, lancado := decimal.Zero, decimal.Zero, decimal.Zero
			for _, l := range linhas {
				proprio, lido := pctItem[l.it.ItemID]
				if !lido {
					if err := tx.QueryRow(ctx, `SELECT comissao_pct FROM itens WHERE id=$1`, l.it.ItemID).Scan(&proprio); err != nil {
						return err
					}
					pctItem[l.it.ItemID] = proprio
				}
				pct := v.pct
				if proprio != nil {
					pct = *proprio
				}
				taxas[l.ordem] = pct
				baseTotal = baseTotal.Add(l.liquido)
				comTotal = comTotal.Add(l.liquido.Mul(pct).Div(decimal.NewFromInt(100)))
			}
			for _, pc := range p.Parcelas {
				x := num.DecOuZero(pc.Valor)
				lancado = lancado.Add(x)
			}
			// Inclui os eventos anteriores ao início: os centavos não podem depender do intervalo consultado.
			eventos, err := eventosComissao(ctx, tx, p.ID, ate, taxas, escalaFrete)
			if err != nil {
				return err
			}
			restantes := map[int]decimal.Decimal{}
			acumulados := map[int]decimal.Decimal{}
			for _, l := range linhas {
				restantes[l.ordem] = l.liquido
			}
			eventoID := "venda"
			// parte diz quanto de cada linha o evento libera (positivo) ou tira (negativo).
			registrar := func(data string, parte func(ordem int) decimal.Decimal, base, com, recebido decimal.Decimal) {
				if detalhes == nil {
					return
				}
				somaBase, somaCom := decimal.Zero, decimal.Zero
				for idx, l := range linhas {
					antes := acumulados[l.ordem]
					depois := antes.Add(parte(l.ordem))
					acumulados[l.ordem] = depois
					b := depois.Round(2).Sub(antes.Round(2))
					pct := taxas[l.ordem].Div(decimal.NewFromInt(100))
					cm := depois.Mul(pct).Round(2).Sub(antes.Mul(pct).Round(2))
					if idx == len(linhas)-1 {
						b = base.Sub(somaBase)
						cm = com.Sub(somaCom)
					}
					somaBase = somaBase.Add(b)
					somaCom = somaCom.Add(cm)
					if data < out.De || data > out.Ate || (b.IsZero() && cm.IsZero()) {
						continue
					}
					*detalhes = append(*detalhes, LinhaComissao{Evento: eventoID, PedidoID: p.ID, ItemID: l.it.ItemID, Vendedor: v.nome, Produto: l.it.Nome, Tipo: l.it.Tipo, Data: data, Regra: v.modo, Loja: p.LojaNome, Cliente: p.ClienteNome, Numero: p.Numero(), Percentual: taxas[l.ordem].StringFixed(2), Quantidade: l.vendido.String(), Base: num.S2(b), Comissao: num.S2(cm), Recebido: num.S2(recebido)})
				}
			}
			linha := ComissaoVenda{PedidoID: p.ID, NumeroVenda: p.Numero(), Data: p.DataVenda, LojaNome: p.LojaNome, ClienteNome: p.ClienteNome, Total: p.Total}
			basePeriodo, comPeriodo, recebidoPeriodo := decimal.Zero, decimal.Zero, decimal.Zero
			ap := novaApuracaoComissao(v.modo == "integral", lancado, baseTotal, comTotal)
			temVenda := false
			noPeriodo := func(d string) bool { return d >= out.De && d <= out.Ate }
			if v.modo == "integral" {
				registrar(p.DataVenda, func(o int) decimal.Decimal { return restantes[o] }, baseTotal.Round(2), comTotal.Round(2), decimal.Zero)
				if noPeriodo(p.DataVenda) {
					basePeriodo, comPeriodo = baseTotal.Round(2), comTotal.Round(2)
					temVenda = true
					recebidoPeriodo = num.DecOuZero(p.Total)
				}
			}
			for _, e := range eventos {
				eventoID = e.ordem
				antesBase, antesCom, antes := ap.base.Round(2), ap.com.Round(2), ap.liberada()
				ap.aplicar(e)
				fracao := ap.liberada()
				base, com := ap.base.Round(2).Sub(antesBase), ap.com.Round(2).Sub(antesCom)
				if e.devolucao == nil {
					if v.modo == "integral" {
						continue
					}
					registrar(e.data, func(o int) decimal.Decimal { return restantes[o].Mul(fracao.Sub(antes)) }, base, com, e.valor)
					if noPeriodo(e.data) {
						temVenda = true
						recebidoPeriodo = recebidoPeriodo.Add(e.valor)
						basePeriodo = basePeriodo.Add(base)
						comPeriodo = comPeriodo.Add(com)
					}
				} else {
					// o que a linha passa a valer (o que restou × fração nova) menos o que já estava liberado
					registrar(e.data, func(o int) decimal.Decimal {
						return restantes[o].Sub(e.itens[o]).Mul(fracao).Sub(restantes[o].Mul(antes))
					}, base, com, decimal.Zero)
					for ordem, valor := range e.itens {
						restantes[ordem] = restantes[ordem].Sub(valor)
					}
					if noPeriodo(e.data) {
						d := *e.devolucao
						d.NumeroVenda, d.LojaNome, d.ClienteNome = p.Numero(), p.LojaNome, p.ClienteNome
						d.Base, d.Comissao = num.S2(base), num.S2(com)
						cv := acc.vendedor(v.vendedor, v.nome, v.pct, v.modo)
						cv.Devolucoes = append(cv.Devolucoes, d)
						acc.soma(v.vendedor, base, com, com.Neg())
						out.QtdDevolucoes++
					}
				}
			}
			// A pendência só aparece para vendas do período (V-06 não lista pendentes; o relatório respeita as mesmas datas das demais linhas).
			if detalhes != nil && v.modo != "integral" && noPeriodo(p.DataVenda) {
				for _, l := range linhas {
					pendente := restantes[l.ordem].Mul(decimal.NewFromInt(1).Sub(ap.fracao()))
					if pendente.IsPositive() {
						*detalhes = append(*detalhes, LinhaComissao{Evento: "pendente", Pendente: true, PedidoID: p.ID, ItemID: l.it.ItemID, Vendedor: v.nome, Produto: l.it.Nome, Tipo: l.it.Tipo, Data: p.DataVenda, Regra: v.modo, Loja: p.LojaNome, Cliente: p.ClienteNome, Numero: p.Numero(), Percentual: taxas[l.ordem].StringFixed(2), Base: num.S2(pendente), Comissao: num.S2(pendente.Mul(taxas[l.ordem]).Div(decimal.NewFromInt(100))), Recebido: "0.00"})
					}
				}
			}
			if temVenda {
				linha.Base, linha.Comissao, linha.Recebido = num.S2(basePeriodo), num.S2(comPeriodo), num.S2(recebidoPeriodo)
				cv := acc.vendedor(v.vendedor, v.nome, v.pct, v.modo)
				cv.Vendas = append(cv.Vendas, linha)
				acc.soma(v.vendedor, basePeriodo, comPeriodo, decimal.Zero)
				out.QtdVendas++
			}
		}
		acc.fechar(&out)
		return nil
	}()
	if err == nil && out.TotalBase == "" {
		out.TotalBase, out.TotalAbatido, out.TotalComissao = "0.00", "0.00", "0.00"
	}
	return out, err
}

// fracaoRecebida é a parte do valor lançado no financeiro que já entrou (de 0 a 1). Sem lançamento, nada foi recebido.
func fracaoRecebida(lancado, recebido decimal.Decimal) decimal.Decimal {
	if !lancado.IsPositive() {
		return decimal.Zero
	}
	if recebido.GreaterThanOrEqual(lancado) {
		return decimal.NewFromInt(1)
	}
	return recebido.Div(lancado)
}

// apuracaoComissao é a parte pura da conta de uma venda: o que resta dela, o que está lançado, o que entrou e a comissão
// acumulada, que é sempre «o que resta × a fração liberada». A baixa muda o que entrou; a devolução muda o que resta e o que
// está lançado, porque abate contas a receber sem mexer nas parcelas do pedido (ROB-140).
type apuracaoComissao struct {
	integral                   bool
	lancado, abatido, recebido decimal.Decimal // lancado = soma das parcelas do pedido; abatido = devoluções até aqui
	restanteBase, restanteCom  decimal.Decimal
	base, com                  decimal.Decimal // acumulados, sem arredondar
}

func novaApuracaoComissao(integral bool, lancado, base, com decimal.Decimal) apuracaoComissao {
	a := apuracaoComissao{integral: integral, lancado: lancado, restanteBase: base, restanteCom: com}
	if integral {
		a.base, a.com = base, com
	}
	return a
}

// fracao é quanto do que segue lançado (parcelas menos o abatido) já entrou.
func (a *apuracaoComissao) fracao() decimal.Decimal {
	lancado := a.lancado.Sub(a.abatido)
	// As devoluções abateram tudo (o abatido pode incluir juros da conta) e algo tinha entrado: não resta nada a receber.
	if a.abatido.IsPositive() && !lancado.IsPositive() && a.recebido.IsPositive() {
		return decimal.NewFromInt(1)
	}
	return fracaoRecebida(lancado, a.recebido)
}

// liberada é a parte da venda que já vale como comissão: na integral, toda.
func (a *apuracaoComissao) liberada() decimal.Decimal {
	if a.integral {
		return decimal.NewFromInt(1)
	}
	return a.fracao()
}

func (a *apuracaoComissao) aplicar(e eventoComissao) {
	if e.devolucao == nil {
		a.recebido = a.recebido.Add(e.valor)
	} else {
		a.restanteBase = a.restanteBase.Sub(e.base)
		a.restanteCom = a.restanteCom.Sub(e.comissao)
		a.abatido = a.abatido.Add(e.abatido)
	}
	f := a.liberada()
	a.base, a.com = a.restanteBase.Mul(f), a.restanteCom.Mul(f)
}

// eventoComissao guarda o principal da baixa ou as linhas devolvidas com suas respectivas taxas.
type eventoComissao struct {
	data, ordem           string
	valor, base, comissao decimal.Decimal
	abatido               decimal.Decimal // só na devolução: quanto ela abateu das contas a receber
	devolucao             *ComissaoDevolucao
	itens                 map[int]decimal.Decimal
}

func eventosComissao(ctx context.Context, tx pgx.Tx, id uuid.UUID, ate time.Time, taxas, escala map[int]decimal.Decimal) ([]eventoComissao, error) {
	eventos := []eventoComissao{}
	rows, err := tx.Query(ctx, `SELECT b.data,b.id,b.valor FROM lancamento_baixas b JOIN lancamentos x ON x.id=b.lancamento_id
      WHERE x.origem='venda' AND x.origem_id=$1 AND x.tipo='receber' AND x.deleted_at IS NULL
        AND x.cancelado_em IS NULL AND b.estornada_em IS NULL AND b.data <= $2 ORDER BY b.data,b.id`, id, ate)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d time.Time
		var bid uuid.UUID
		var valor decimal.Decimal
		if err := rows.Scan(&d, &bid, &valor); err != nil {
			rows.Close()
			return nil, err
		}
		eventos = append(eventos, eventoComissao{data: d.Format("2006-01-02"), ordem: "0" + bid.String(), valor: valor})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT d.id,d.codigo,d.tipo,d.created_at::date,d.valor,d.abatido,di.pedido_ordem,di.valor
      FROM devolucoes d JOIN devolucao_itens di ON di.devolucao_id=d.id
      WHERE d.pedido_id=$1 AND d.situacao='concluida' AND d.created_at::date <= $2 ORDER BY d.created_at,d.id,di.pedido_ordem`, id, ate)
	if err != nil {
		return nil, err
	}
	indices := map[uuid.UUID]int{}
	for rows.Next() {
		var d ComissaoDevolucao
		var data time.Time
		var ordem int
		var valor, abatido, linha decimal.Decimal
		if err := rows.Scan(&d.DevolucaoID, &d.Codigo, &d.Tipo, &data, &valor, &abatido, &ordem, &linha); err != nil {
			rows.Close()
			return nil, err
		}
		idx, ok := indices[d.DevolucaoID]
		if !ok {
			d.Data, d.PedidoID, d.Valor = data.Format("2006-01-02"), id, num.S2(valor)
			idx = len(eventos)
			indices[d.DevolucaoID] = idx
			eventos = append(eventos, eventoComissao{data: d.Data, ordem: "1" + d.DevolucaoID.String(), abatido: abatido, devolucao: &d, itens: map[int]decimal.Decimal{}})
		}
		if k, ok := escala[ordem]; ok {
			linha = linha.Mul(k)
		}
		e := &eventos[idx]
		e.itens[ordem] = e.itens[ordem].Add(linha)
		e.base = e.base.Add(linha)
		e.comissao = e.comissao.Add(linha.Mul(taxas[ordem]).Div(decimal.NewFromInt(100)))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(eventos, func(i, j int) bool {
		if eventos[i].data != eventos[j].data {
			return eventos[i].data < eventos[j].data
		}
		return eventos[i].ordem < eventos[j].ordem
	})
	return eventos, nil
}

// acumuladorComissoes agrupa as linhas por vendedor e soma base, comissão e o que foi abatido.
type acumuladorComissoes struct {
	porVendedor             map[uuid.UUID]*ComissaoVendedor
	base, comissao, abatido map[uuid.UUID]decimal.Decimal
	ordem                   []uuid.UUID
}

func newAcumuladorComissoes() *acumuladorComissoes {
	return &acumuladorComissoes{porVendedor: map[uuid.UUID]*ComissaoVendedor{}, base: map[uuid.UUID]decimal.Decimal{}, comissao: map[uuid.UUID]decimal.Decimal{}, abatido: map[uuid.UUID]decimal.Decimal{}}
}

func (a *acumuladorComissoes) vendedor(id uuid.UUID, nome string, pct decimal.Decimal, lib string) *ComissaoVendedor {
	cv := a.porVendedor[id]
	if cv == nil {
		cv = &ComissaoVendedor{VendedorID: id, Nome: nome, Percentual: pct.StringFixed(2), Liberacao: lib, Vendas: []ComissaoVenda{}, Devolucoes: []ComissaoDevolucao{}}
		a.porVendedor[id] = cv
		a.ordem = append(a.ordem, id)
	}
	return cv
}

func (a *acumuladorComissoes) soma(id uuid.UUID, base, comissao, abatido decimal.Decimal) {
	a.base[id], a.comissao[id], a.abatido[id] = a.base[id].Add(base), a.comissao[id].Add(comissao), a.abatido[id].Add(abatido)
}

func (a *acumuladorComissoes) fechar(out *RelatorioComissoes) {
	totBase, totCom, totAbat := decimal.Zero, decimal.Zero, decimal.Zero
	for _, id := range a.ordem {
		cv := a.porVendedor[id]
		cv.Base, cv.Comissao, cv.Abatido = num.S2(a.base[id]), num.S2(a.comissao[id]), num.S2(a.abatido[id])
		out.Vendedores = append(out.Vendedores, *cv)
		totBase, totCom, totAbat = totBase.Add(a.base[id]), totCom.Add(a.comissao[id]), totAbat.Add(a.abatido[id])
	}
	slices.SortStableFunc(out.Vendedores, func(a, b ComissaoVendedor) int { return br.CompararNome(a.Nome, b.Nome) })
	out.TotalBase, out.TotalAbatido, out.TotalComissao = num.S2(totBase), num.S2(totAbat), num.S2(totCom)
}
