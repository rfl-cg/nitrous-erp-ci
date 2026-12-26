package relatorios

import (
	"context"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/db"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// CRED-03: «Crédito dos clientes». Limite, em uso, comprometido, disponível e % do limite por cliente.
// Os números vêm de cadastros.CreditosDosClientes, a mesma conta da ficha e da conferência de limite na venda.
const (
	RelatorioCreditoClientesID = "credito-clientes"
	creditoClientesTeto        = 5000 // clientes analisados por geração; acima disso o filtro precisa ser mais estreito
)

func creditoClientes() *Def {
	return &Def{Perms: []string{"relatorios.financeiro.ver", "cadastros.clientes.ver", "financeiro.receber.ver"}, AceitaLoja: true, LojaPadrao: "todas", Run: rodarCreditoClientes,
		Info: RelatorioInfo{ID: RelatorioCreditoClientesID, Grupo: GrupoFinanceiro, Titulo: "Crédito dos clientes",
			Descricao:   "Por cliente: limite de crédito, o que está em uso (contas a receber em aberto), o comprometido (vendas aprovadas sem financeiro), o disponível e a porcentagem do limite.",
			OrdemPadrao: "percentual", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{
				{"vendedor_id", "Vendedor", TipoPessoa, nil},
				{"acima_limite", "Acima do limite", TipoEscolha, opcoesSimNao},
				{"acima_percentual", "Acima de (% do limite)", TipoTexto, nil},
				{"sem_limite", "Sem limite definido", TipoEscolha, opcoesSimNao},
			}),
			Colunas: colunasDe([]colunaDef{
				{"cliente", "Cliente", TipoTexto, "cliente", true, false},
				{"limite", "Limite", TipoDinheiro, "limite", true, false},
				{"em_uso", "Em uso", TipoDinheiro, "em_uso", true, false},
				{"comprometido", "Comprometido", TipoDinheiro, "comprometido", true, false},
				{"disponivel", "Disponível", TipoDinheiro, "disponivel", true, false},
				{"percentual", "% do limite", TipoNumero, "percentual", true, false},
				{"pode_exceder", "Pode exceder", TipoTexto, "", true, false},
				{"vendedor", "Vendedor", TipoTexto, "vendedor", true, false},
				{"documento", "Documento", TipoTexto, "", false, false},
				{"telefone", "Telefone", TipoTexto, "", false, false},
			}),
		},
	}
}

type creditoLinha struct {
	id                                     uuid.UUID
	cliente, vendedor, documento, telefone string
	limite                                 *decimal.Decimal
	emUso, comprometido, disponivel, pct   decimal.Decimal
	excede, podeExceder                    bool
}

// percentualAcima lê o filtro «acima de X% do limite»: vazio = sem filtro; ok=false para texto que não é número entre 0 e 100000.
func percentualAcima(v string) (*decimal.Decimal, bool) {
	if strings.TrimSpace(v) == "" {
		return nil, true
	}
	d, ok := num.Texto(v)
	if !ok || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100000)) {
		return nil, false
	}
	return &d, true
}

func rodarCreditoClientes(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	if acesso.Restrito(ctx, acesso.ClasseCredito) { // PERM-17: o relatório inteiro é de crédito
		return out, apperr.Forbidden("O seu acesso não permite consultar dados de crédito.")
	}
	semLimite := c.F["sem_limite"] == "sim"
	soAcima := c.F["acima_limite"] == "sim"
	minPct, ok := percentualAcima(c.F["acima_percentual"])
	if !ok {
		return out, apperr.Invalid(map[string]string{"acima_percentual": "Informe um número maior ou igual a zero."})
	}
	b := &db.Condicoes{}
	b.Raw("p.papel = 'cliente' AND p.deleted_at IS NULL")
	if err := aplicarEscopo(ctx, tx, b, acesso.DomClientes, "p"); err != nil { // PERM-05: só a carteira da pessoa
		return out, err
	}
	// sem filtro de limite no SQL: o limite efetivo (próprio ou da rede, CRED-02) vem do cálculo de crédito e é conferido abaixo
	if v := c.F["vendedor_id"]; v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return out, apperr.InvalidMsg("Identificador inválido.")
		}
		if err := confere(ctx, tx, id, "vendedor_id"); err != nil {
			return out, err
		}
		b.Add("p.vendedor_id = ?", v)
	}
	rows, err := tx.Query(ctx, `SELECT p.id, coalesce(nullif(p.razao_social,''), p.nome), coalesce(f.nome,''), coalesce(p.documento,''),
			coalesce(nullif(p.telefone,''), p.celular, ''), p.permite_exceder_limite
		FROM pessoas p LEFT JOIN funcionarios f ON f.id = p.vendedor_id WHERE `+joinE(b.Onde)+` ORDER BY p.id LIMIT `+strconv.Itoa(creditoClientesTeto+1), b.Args...)
	if err != nil {
		return out, err
	}
	var linhas []*creditoLinha
	for rows.Next() {
		l := &creditoLinha{}
		if err := rows.Scan(&l.id, &l.cliente, &l.vendedor, &l.documento, &l.telefone, &l.podeExceder); err != nil {
			rows.Close()
			return out, err
		}
		linhas = append(linhas, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	if len(linhas) > creditoClientesTeto {
		return out, apperr.InvalidMsg("O número de clientes excede o limite de análise.  Filtre por vendedor ou por loja, ou use «sem limite definido».")
	}
	ids := make([]uuid.UUID, len(linhas))
	for i, l := range linhas {
		ids[i] = l.id
	}
	// Loja escolhida ou usuário restrito (S-04): em uso e comprometido só das lojas visíveis, como na ficha.
	var lojas []uuid.UUID
	if c.LojasFiltrar {
		lojas = c.Lojas
		if lojas == nil {
			lojas = []uuid.UUID{}
		}
	}
	creditos, err := cadastros.CreditosDosClientes(ctx, tx, ids, lojas)
	if err != nil {
		return out, err
	}
	var visiveis []*creditoLinha
	var totLimite, totUso, totComp decimal.Decimal
	acima := 0
	for _, l := range linhas {
		cr := creditos[l.id]
		l.limite, l.emUso, l.comprometido, l.podeExceder = cr.Limite, cr.EmUso, cr.Comprometido, cr.PermiteExceder
		exposto := cr.EmUso.Add(cr.Comprometido)
		if cr.Limite != nil {
			l.disponivel = cr.Limite.Sub(exposto)
			l.pct = pctDoLimite(exposto, cr.Limite)
			l.excede = exposto.GreaterThan(*cr.Limite)
		} else if !exposto.IsPositive() {
			continue // sem limite e sem dívida: nada a mostrar
		}
		// «sem limite» é sem limite efetivo (nem o próprio nem o da rede, CRED-02)
		if semLimite != (cr.Limite == nil) {
			continue
		}
		if soAcima && !l.excede || minPct != nil && (cr.Limite == nil || !l.pct.GreaterThan(*minPct)) {
			continue
		}
		visiveis = append(visiveis, l)
		if cr.Limite != nil {
			totLimite = totLimite.Add(*cr.Limite)
		}
		totUso, totComp = totUso.Add(cr.EmUso), totComp.Add(cr.Comprometido)
		if l.excede {
			acima++
		}
	}
	sort.SliceStable(visiveis, func(i, j int) bool {
		a, b := visiveis[i], visiveis[j]
		var cmp int
		switch c.OrdemSQL {
		case "cliente":
			cmp = strings.Compare(strings.ToLower(a.cliente), strings.ToLower(b.cliente))
		case "vendedor":
			cmp = strings.Compare(strings.ToLower(a.vendedor), strings.ToLower(b.vendedor))
		case "limite":
			cmp = cmpLimite(a, b)
		case "em_uso":
			cmp = a.emUso.Cmp(b.emUso)
		case "comprometido":
			cmp = a.comprometido.Cmp(b.comprometido)
		case "disponivel":
			cmp = a.disponivel.Cmp(b.disponivel)
		default:
			cmp = a.pct.Cmp(b.pct)
			if cmp == 0 {
				cmp = a.emUso.Add(a.comprometido).Cmp(b.emUso.Add(b.comprometido))
			}
		}
		if cmp == 0 {
			return strings.ToLower(a.cliente) < strings.ToLower(b.cliente)
		}
		if c.Desc {
			return cmp > 0
		}
		return cmp < 0
	})
	out.Total = len(visiveis)
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Clientes", Valor: strconv.Itoa(out.Total), Tipo: "numero"},
		{Rotulo: "Acima do limite", Valor: strconv.Itoa(acima), Tipo: "numero", Detalhe: "em uso mais comprometido excede o limite"},
		{Rotulo: "Limite total", Valor: totLimite.StringFixed(2), Tipo: "dinheiro"},
		{Rotulo: "Em uso", Valor: totUso.StringFixed(2), Tipo: "dinheiro"},
		{Rotulo: "Comprometido", Valor: totComp.StringFixed(2), Tipo: "dinheiro"},
	}
	fim := min(c.Offset+c.Limite, len(visiveis))
	if c.Offset < fim {
		for _, l := range visiveis[c.Offset:fim] {
			linha := map[string]string{"cliente_id": l.id.String(), "cliente": l.cliente, "em_uso": l.emUso.StringFixed(2), "comprometido": l.comprometido.StringFixed(2),
				"vendedor": l.vendedor, "documento": l.documento, "telefone": l.telefone, "pode_exceder": "Não"}
			if l.podeExceder {
				linha["pode_exceder"] = "Sim"
			}
			if l.limite != nil {
				linha["limite"], linha["disponivel"], linha["percentual"] = l.limite.StringFixed(2), l.disponivel.StringFixed(2), l.pct.StringFixed(2)
			}
			out.Linhas = append(out.Linhas, linha)
		}
	}
	return out, nil
}

// pctDoLimite é a porcentagem do limite já comprometida (em uso + comprometido), com 2 casas. No produto limite zero (ou
// negativo, que a migração do GestãoClick pode trazer) é «sem limite»: cadastros.creditosDeClientes já o devolve como nil e o
// relatório o mostra na lista «sem limite definido», sem % (ROB-119). Esta função é a segunda trava: se um limite ≤ 0 chegar
// até aqui, dá 0,00 em vez de dividir (o Div do decimal entra em pânico com divisor zero e derrubaria o relatório inteiro).
func pctDoLimite(exposto decimal.Decimal, limite *decimal.Decimal) decimal.Decimal {
	if limite == nil || !limite.IsPositive() {
		return decimal.Zero
	}
	return exposto.Mul(cem).Div(*limite).Round(2)
}

func cmpLimite(a, b *creditoLinha) int {
	switch {
	case a.limite == nil && b.limite == nil:
		return 0
	case a.limite == nil:
		return -1
	case b.limite == nil:
		return 1
	}
	return a.limite.Cmp(*b.limite)
}
