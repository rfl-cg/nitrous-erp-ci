package financeiro

import (
	"context"
	"fmt"
	"maps"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acessolog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

type FiltroLancamentos struct {
	Q                string `query:"q" doc:"Descrição, nome da pessoa, nº do lançamento ou NF-e"`
	LojaID           string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	Numero           int64  `query:"numero" doc:"Código (nº) do lançamento"`
	Descricao        string `query:"descricao"`
	PlanoContaID     string `query:"plano_conta_id"`
	CentroCustoID    string `query:"centro_custo_id"`
	FormaPagamentoID string `query:"forma_pagamento_id"`
	ContaBancariaID  string `query:"conta_bancaria_id"`
	SituacaoID       string `query:"situacao_id"`
	PessoaID         string `query:"pessoa_id" doc:"Cliente, fornecedor ou transportadora"`
	FuncionarioID    string `query:"funcionario_id"`
	De               string `query:"de" doc:"Vencimento inicial (AAAA-MM-DD)"`
	Ate              string `query:"ate" doc:"Vencimento final (AAAA-MM-DD)"`
	ValorDe          string `query:"valor_de"`
	ValorAte         string `query:"valor_ate"`
	Status           string `query:"status" enum:"em_aberto,parcial,atrasado,confirmado,cancelado,vencem_hoje,a_vencer," doc:"atrasado = vencidos; confirmado = pagos/recebidos. Vazio: todos, exceto os cancelados"`
	NFe              string `query:"nfe"`
	NFSe             string `query:"nfse"`
	Origem           string `query:"origem" enum:"manual,venda,compra,transferencia,conta_fixa,devolucao,devolucao_compra,nota,nfse_recebida,antecipacao_parcial,adiantamento,fatura_cartao,"`
	OrigemID         string `query:"origem_id" doc:"Lançamentos de uma venda, compra ou nota fiscal (vale em qualquer loja)"`
	CampoExtra       string `query:"campo_extra" doc:"Id do campo extra para filtrar"`
	ValorExtra       string `query:"valor_extra" doc:"Valor do campo extra (contém)"`
	Sort             string `query:"sort" enum:"vencimento,competencia,data_baixa,numero,descricao,entidade,valor,situacao," doc:"Padrão: vencimento"`
	Order            string `query:"order" enum:"asc,desc," doc:"Padrão: asc"`
	Page             int    `query:"page" default:"1" minimum:"1"`
	PerPage          int    `query:"per_page" minimum:"1" maximum:"500"`
	// IDs restringe a lista a estes lançamentos (uso interno: conferência da migração); não é parâmetro da API.
	IDs []uuid.UUID `json:"-"`
}

type LancamentoCartao struct {
	Quantidade int    `json:"quantidade"`
	Valor      string `json:"valor"`
}

type ResumoLancamentos struct {
	Total      LancamentoCartao `json:"total" doc:"Todos os lançamentos do período (sem os cancelados): soma dos totais"`
	Vencidos   LancamentoCartao `json:"vencidos" doc:"Em aberto com vencimento no passado: soma dos saldos"`
	VencemHoje LancamentoCartao `json:"vencem_hoje" doc:"Em aberto com vencimento hoje: soma dos saldos"`
	AVencer    LancamentoCartao `json:"a_vencer" doc:"Em aberto com vencimento futuro: soma dos saldos"`
	Pagos      LancamentoCartao `json:"pagos" doc:"Quantidade de quitados; valor = soma do que já foi baixado (inclui baixas parciais)"`
}

type PaginaLancamentos struct {
	Items    []LancamentoResumo `json:"items"`
	Total    int                `json:"total"`
	Page     int                `json:"page"`
	PerPage  int                `json:"per_page"`
	Soma     string             `json:"soma" doc:"Soma dos totais filtrados"`
	UltimoEm *time.Time         `json:"ultimo_em" doc:"Vencimento mais recente, sem o período"`
	Resumo   ResumoLancamentos  `json:"resumo" doc:"Cartões do topo: respondem ao período e à busca, mas ignoram o filtro de status"`
}

var ordenacoes = map[string]string{
	"vencimento": "l.vencimento", "competencia": "l.competencia", "data_baixa": "l.data_baixa", "numero": "l.numero",
	"descricao": "lower(l.descricao)", "entidade": "lower(coalesce(p.razao_social, p.nome, fu.nome, ''))", "valor": totalSQL, "situacao": "s.ordem",
}

func (s *Service) Listar(ctx context.Context, tipo string, fl FiltroLancamentos) (PaginaLancamentos, error) {
	if err := tipoValido(tipo); err != nil {
		return PaginaLancamentos{}, err
	}
	if err := perms.Require(ctx, permLanc(tipo, "ver")); err != nil {
		return PaginaLancamentos{}, err
	}
	jan := s.db.Janela(ctx, fl.Page, fl.PerPage, 500)
	page, per := jan.Page, jan.Per
	out := PaginaLancamentos{Items: []LancamentoResumo{}, Page: page, PerPage: per, Soma: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := db.SemJIT(ctx, tx); err != nil {
			return err
		}
		c := db.NovasCondicoes("l.deleted_at IS NULL", "l.tipo = $1").ComArgs(tipo)
		f := apperr.Fields{} // filtro ilegível é 422: nunca descartado (a lista voltaria inteira)
		filtroLoja := fl.LojaID
		if fl.OrigemID != "" { // a lista de um documento mostra todas as lojas dele (as do usuário, se ele é restrito)
			filtroLoja = "todas"
		}
		if lojas, filtrar, err := perms.FiltroLojas(ctx, tx, filtroLoja); err != nil {
			return err
		} else if filtrar {
			c.Add("l.loja_id = ANY(?)", lojas)
		}
		if tipo == "receber" { // PERM-05: só as contas que a pessoa alcança (pedido dela, carteira dela), se a empresa ligou o escopo
			pred, err := acesso.Escopo(ctx, tx, acesso.DomReceber, acesso.OpVer)
			if err != nil {
				return err
			}
			pred.Aplicar(c, "l")
		}
		maps.Copy(f, c.AddIDs(db.ColID{Col: "l.forma_pagamento_id", ID: fl.FormaPagamentoID}, db.ColID{Col: "l.conta_bancaria_id", ID: fl.ContaBancariaID},
			db.ColID{Col: "l.pessoa_id", ID: fl.PessoaID}, db.ColID{Col: "l.funcionario_id", ID: fl.FuncionarioID}, db.ColID{Col: "l.origem_id", ID: fl.OrigemID}))
		// plano de contas e centro de custo valem também para as linhas do rateio
		if id, ok := db.IDFiltro(f, "plano_conta_id", fl.PlanoContaID); ok {
			c.Add("(l.plano_conta_id = ? OR EXISTS (SELECT 1 FROM lancamento_rateios r WHERE r.lancamento_id = l.id AND r.plano_conta_id = ?))", id)
		}
		if id, ok := db.IDFiltro(f, "centro_custo_id", fl.CentroCustoID); ok {
			c.Add("(l.centro_custo_id = ? OR EXISTS (SELECT 1 FROM lancamento_rateios r WHERE r.lancamento_id = l.id AND r.centro_custo_id = ?))", id)
		}
		if len(fl.IDs) > 0 {
			c.Add("l.id = ANY(?)", fl.IDs)
		}
		if fl.Origem != "" {
			c.Add("l.origem = ?", fl.Origem)
		}
		if fl.Numero > 0 {
			c.Add("l.numero = ?", fl.Numero)
		}
		if d := strings.TrimSpace(fl.Descricao); d != "" {
			c.Add(busca.SemAcento("l.descricao")+" LIKE ?", busca.Contem(busca.Norm(d))) // sem acento nem caixa
		}
		if n := strings.TrimSpace(fl.NFe); n != "" {
			c.Add("l.nfe ILIKE ?", busca.Contem(n))
		}
		if n := strings.TrimSpace(fl.NFSe); n != "" {
			c.Add("l.nfse ILIKE ?", busca.Contem(n))
		}
		if q := strings.TrimSpace(fl.Q); q != "" {
			if err := filtrarPorTexto(ctx, tx, c, q); err != nil {
				return err
			}
		}
		if fl.CampoExtra != "" && strings.TrimSpace(fl.ValorExtra) != "" {
			defs, err := cadastros.DefsExtras(ctx, tx, "lancamento")
			if err != nil {
				return err
			}
			cadastros.ContemExtra(c, "l.campos_extras", fl.CampoExtra, defs[fl.CampoExtra], fl.ValorExtra)
		}
		if v := strings.TrimSpace(fl.ValorDe); v != "" {
			c.Add(totalSQL+" >= ?", num.Dec(f, "valor_de", v))
		}
		if v := strings.TrimSpace(fl.ValorAte); v != "" {
			c.Add(totalSQL+" <= ?", num.Dec(f, "valor_ate", v))
		}
		semPeriodo := strings.Join(c.Onde, " AND ")
		nSem := len(c.Args)
		if d := num.Data(f, "de", fl.De, false); d != nil {
			c.Add("l.vencimento >= ?", *d)
		}
		if d := num.Data(f, "ate", fl.Ate, false); d != nil {
			c.Add("l.vencimento <= ?", *d)
		}
		situacao, temSituacao := db.IDFiltro(f, "situacao_id", fl.SituacaoID)
		if err := f.Err(); err != nil {
			return err
		}
		from := lancFrom
		sitFiltrada := false
		if temSituacao {
			c.Add("l.situacao_id = ?", situacao)
			sitFiltrada = true
		}
		// cartões: os filtros, menos o status, e sem os cancelados
		cartoes := strings.Join(c.Onde, " AND ") + " AND l.cancelado_em IS NULL"
		if !sitFiltrada {
			cartoes += " AND s.exibir_listagem"
		}
		nCartoes := len(c.Args)
		lista := strings.Join(c.Onde, " AND ")
		switch fl.Status {
		case "cancelado":
			lista += " AND l.cancelado_em IS NOT NULL"
		case "":
			lista += " AND l.cancelado_em IS NULL"
			if !sitFiltrada {
				lista += " AND s.exibir_listagem"
			}
		case "vencem_hoje":
			lista += " AND l.cancelado_em IS NULL AND NOT s.quitado AND l.vencimento = " + hojeSQL()
		case "a_vencer":
			lista += " AND l.cancelado_em IS NULL AND NOT s.quitado AND l.vencimento > " + hojeSQL()
		default:
			lista += fmt.Sprintf(" AND l.cancelado_em IS NULL AND %s = %s", statusSQL(), c.Param(fl.Status))
		}

		// cartões
		var r ResumoLancamentos
		var tot, venc, hojeV, aVencer, pago decimal.Decimal
		abertoVenc := "NOT s.quitado AND l.vencimento < " + hojeSQL()
		abertoHoje := "NOT s.quitado AND l.vencimento = " + hojeSQL()
		abertoFut := "NOT s.quitado AND l.vencimento > " + hojeSQL()
		if err := tx.QueryRow(ctx, `SELECT count(*)::int, coalesce(sum(`+totalSQL+`),0),
				count(*) FILTER (WHERE `+abertoVenc+`)::int, coalesce(sum(`+saldoSQL+`) FILTER (WHERE `+abertoVenc+`),0),
				count(*) FILTER (WHERE `+abertoHoje+`)::int, coalesce(sum(`+saldoSQL+`) FILTER (WHERE `+abertoHoje+`),0),
				count(*) FILTER (WHERE `+abertoFut+`)::int, coalesce(sum(`+saldoSQL+`) FILTER (WHERE `+abertoFut+`),0),
				count(*) FILTER (WHERE s.quitado)::int, coalesce(sum(l.valor_pago - `+pagoComCreditoSQL+`),0)`+from+` WHERE `+cartoes, c.Args[:nCartoes]...).
			Scan(&r.Total.Quantidade, &tot, &r.Vencidos.Quantidade, &venc, &r.VencemHoje.Quantidade, &hojeV, &r.AVencer.Quantidade, &aVencer, &r.Pagos.Quantidade, &pago); err != nil {
			return err
		}
		r.Total.Valor, r.Vencidos.Valor, r.VencemHoje.Valor, r.AVencer.Valor, r.Pagos.Valor = num.S2(tot), num.S2(venc), num.S2(hojeV), num.S2(aVencer), num.S2(pago)
		out.Resumo = r

		// Sem filtro adicional, os cartões já calcularam a quantidade e a soma da lista.
		out.Total, out.Soma = r.Total.Quantidade, r.Total.Valor
		if lista != cartoes {
			var soma decimal.Decimal
			// x:ok sql: totalSQL e from são constantes do pacote; lista é where com $n
			if err := tx.QueryRow(ctx, `SELECT count(*)::int, coalesce(sum(`+totalSQL+`),0)`+from+` WHERE `+lista, c.Args...).Scan(&out.Total, &soma); err != nil {
				return err
			}
			out.Soma = num.S2(soma)
		}
		if err := tx.QueryRow(ctx, `SELECT max(l.vencimento)::timestamptz`+from+` WHERE `+semPeriodo, c.Args[:nSem]...).Scan(&out.UltimoEm); err != nil {
			return err
		}
		col, ok := ordenacoes[fl.Sort]
		if fl.Sort == "descricao" && authctx.Atual(ctx).Suporte != nil { // CD-17: a ordem revelaria a descrição oculta
			ok = false
		}
		if !ok {
			col = ordenacoes["vencimento"]
		}
		dir := db.DirecaoDe(fl.Order)
		// x:ok sql: col vem do mapa fechado ordenacoes e dir só ASC/DESC; lista com $n
		rows, err := tx.Query(ctx, lancSelect()+` WHERE `+lista+
			fmt.Sprintf(` ORDER BY %s %s NULLS LAST, l.numero %s, l.parcela`, col, dir, dir)+jan.SQL(), c.Args...)
		if err != nil {
			return err
		}
		linhas, err := pgx.CollectRows(rows, lerLinha)
		if err != nil {
			return err
		}
		for _, x := range linhas {
			out.Items = append(out.Items, x.resumo())
		}
		return nil
	})
	if err == nil && tipo == Receber {
		acessolog.ListaSensivel(ctx, "financeiro", "financeiro.receber", len(out.Items), fl.Q)
	}
	return out, err
}

// MaxIDsDaBusca: até este número de lançamentos achados a busca vira um filtro por id. Acima dele («venda», numa lista em que quase
// tudo é venda) repetir a comparação exata sai mais barato que levar os ids à aplicação e devolvê-los a cada consulta.
// Variável só para o teste poder exercitar os dois caminhos.
var MaxIDsDaBusca = 10_000

// filtrarPorTexto aplica a caixa de busca da lista: descrição, nome da pessoa ou do funcionário, NF-e e nº do lançamento, cada um
// sem acento. A comparação do texto é feita uma vez só, sobre os lançamentos dos filtros já postos em c, e o que ela acha vira um
// filtro por id: antes, cartões, contagem, «último vencimento» e página repetiam a comparação cada um (MOTOR-63B).
// Os nomes são resolvidos nos cadastros, uma vez, e não a cada lançamento. c só pode conter condições sobre o alias l.
// Quando o texto exato acha mais que MaxIDsDaBusca, a própria condição vai para c (ver a constante).
func filtrarPorTexto(ctx context.Context, tx pgx.Tx, c *db.Condicoes, q string) error {
	termos := busca.Termos(q)
	fuzzy, err := busca.Sonda(ctx, tx, "lancamentos", busca.SemAcento("descricao"), termos) // achou pouco: soma os parecidos
	if err != nil {
		return err
	}
	descricao, pessoa, funcionario := "l.descricao", []string{"x.razao_social", "x.nome"}, "y.nome"
	if authctx.Atual(ctx).Suporte != nil { // CD-17: a descrição sai oculta para o suporte, e a busca não passa por ela
		descricao, pessoa, fuzzy = "", []string{busca.NomeNoSuporte(ctx, "x.razao_social"), busca.NomeNoSuporte(ctx, "x.nome")}, false
	}
	// comTexto põe a condição do texto em `em`, com os $n na ordem dos argumentos dele
	comTexto := func(em *db.Condicoes) {
		todas := func(cols ...string) []string {
			var cs []string
			for _, col := range cols {
				var cond string
				if cond, em.Args = busca.Todas(busca.SemAcento(col), termos, fuzzy, false, em.Args); cond != "" {
					cs = append(cs, cond)
				}
			}
			return cs
		}
		var cs []string
		if descricao != "" {
			cs = todas(descricao)
		}
		if p := todas(pessoa...); len(p) > 0 {
			cs = append(cs, "l.pessoa_id IN (SELECT x.id FROM pessoas x WHERE "+strings.Join(p, " OR ")+")")
		}
		if f := todas(funcionario); len(f) > 0 {
			cs = append(cs, "l.funcionario_id IN (SELECT y.id FROM funcionarios y WHERE "+strings.Join(f, " OR ")+")")
		}
		n := em.Param(busca.Contem(q)) // o mesmo $n nas duas condições
		cs = append(cs, "l.nfe ILIKE "+n, "l.numero::text = trim(both '%' from "+n+")")
		em.Raw("(" + strings.Join(cs, " OR ") + ")")
	}
	dentro := &db.Condicoes{Onde: slices.Clone(c.Onde), Args: slices.Clone(c.Args)}
	comTexto(dentro)
	sql := "SELECT l.id FROM lancamentos l " + dentro.Clausula()
	if !fuzzy { // com os parecidos a comparação é cara por linha: vale a lista inteira, de qualquer tamanho
		sql += fmt.Sprintf(" LIMIT %d", MaxIDsDaBusca+1)
	}
	// x:ok sql: Onde só tem as condições fixas da lista e as do motor de busca (texto em $n); o limite é inteiro
	rows, err := tx.Query(ctx, sql, dentro.Args...)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		c.Raw("false")
		return nil
	}
	if !fuzzy && len(ids) > MaxIDsDaBusca { // o texto acha quase tudo: levar e trazer os ids custa mais que comparar de novo
		comTexto(c)
		return nil
	}
	c.Add("l.id = ANY(?)", ids)
	return nil
}

// ---------- Resumo geral (cartões e MCP) ----------

type FinLadoResumo struct {
	QuantidadeAberto int    `json:"-"`
	Quantidade       int    `json:"quantidade"`
	Total            string `json:"total" doc:"Soma dos totais dos lançamentos com vencimento no período"`
	Quitado          string `json:"quitado" doc:"Já pago ou recebido"`
	Aberto           string `json:"aberto" doc:"Saldo pendente de quitação"`
	Vencido          string `json:"vencido" doc:"Parte do saldo em aberto com vencimento no passado"`
	VencemHoje       string `json:"vencem_hoje"`
	AVencer          string `json:"a_vencer"`
}

type FinContaSaldo struct {
	ID    uuid.UUID `json:"id"`
	Nome  string    `json:"nome"`
	Saldo string    `json:"saldo"`
}

type ResumoFinanceiro struct {
	De                string          `json:"de"`
	Ate               string          `json:"ate"`
	Receber           FinLadoResumo   `json:"receber"`
	Pagar             FinLadoResumo   `json:"pagar"`
	ResultadoPrevisto string          `json:"resultado_previsto" doc:"Total a receber menos total a pagar no período"`
	ResultadoQuitado  string          `json:"resultado_quitado" doc:"Recebido menos pago no período"`
	SaldoContas       string          `json:"saldo_contas" doc:"Soma dos saldos das contas bancárias ativas"`
	Contas            []FinContaSaldo `json:"contas"`
}

// Resumo soma pagar e receber de um período (por vencimento). Padrão: o mês atual, na loja ativa.
func (s *Service) Resumo(ctx context.Context, de, ate string) (ResumoFinanceiro, error) {
	return s.ResumoEscopo(ctx, de, ate, nil)
}

// EscopoLojas são as lojas já resolvidas e conferidas pelo chamador (o painel): Filtrar=false = todas as lojas da empresa.
type EscopoLojas struct {
	IDs     []uuid.UUID
	Filtrar bool
}

func (e *EscopoLojas) resolver(ctx context.Context, tx pgx.Tx, loja string) ([]uuid.UUID, bool, error) {
	if e != nil {
		return e.IDs, e.Filtrar, nil
	}
	return perms.FiltroLojas(ctx, tx, loja)
}

// ResumoEscopo é o Resumo para um conjunto de lojas. Com esc nil vale a loja ativa, como no Resumo.
func (s *Service) ResumoEscopo(ctx context.Context, de, ate string, esc *EscopoLojas) (ResumoFinanceiro, error) {
	return s.resumoEscopo(ctx, de, ate, esc, true)
}

// ResumoAtualEscopo inclui todos os vencimentos para compor o saldo atual.
func (s *Service) ResumoAtualEscopo(ctx context.Context, esc *EscopoLojas) (ResumoFinanceiro, error) {
	return s.resumoEscopo(ctx, "", "", esc, false)
}

// sqlLadoResumo (D-10) lê o resumo por vencimento (resumo_financeiro_dia, mantido por gatilho na mesma transação) em vez dos
// lançamentos. Mesmas oito colunas da consulta direta, menos a parte paga com crédito do cliente, que o chamador desconta.
func sqlLadoResumo() string {
	return `SELECT coalesce(sum(r.qtd),0)::int, coalesce(sum(r.qtd_com_saldo) FILTER (WHERE NOT r.quitado),0)::int, coalesce(sum(r.total),0), coalesce(sum(r.pago),0),
			coalesce(sum(r.saldo) FILTER (WHERE NOT r.quitado),0),
			coalesce(sum(r.saldo) FILTER (WHERE NOT r.quitado AND r.vencimento < ` + hojeSQL() + `),0),
			coalesce(sum(r.saldo) FILTER (WHERE NOT r.quitado AND r.vencimento = ` + hojeSQL() + `),0),
			coalesce(sum(r.saldo) FILTER (WHERE NOT r.quitado AND r.vencimento > ` + hojeSQL() + `),0)
		FROM resumo_financeiro_dia r
		WHERE r.tipo = $1 AND ($2::uuid[] IS NULL OR r.loja_id = ANY($2))`
}

func (s *Service) resumoEscopo(ctx context.Context, de, ate string, esc *EscopoLojas, comPeriodo bool) (ResumoFinanceiro, error) {
	verReceber, verPagar := perms.Has(ctx, "financeiro.receber.ver"), perms.Has(ctx, "financeiro.pagar.ver")
	out := ResumoFinanceiro{Contas: []FinContaSaldo{}}
	if !verReceber && !verPagar {
		return out, perms.Require(ctx, "financeiro.receber.ver|financeiro.pagar.ver")
	}
	f := apperr.Fields{}
	h := br.HojeData()
	ini, fim := br.MesDe(h)
	if d := num.Data(f, "de", de, false); d != nil {
		ini = *d
	}
	if d := num.Data(f, "ate", ate, false); d != nil {
		fim = *d
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	if comPeriodo {
		out.De, out.Ate = ini.Format("2006-01-02"), fim.Format("2006-01-02")
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// sem escopo: a loja ativa; com escopo: as lojas pedidas (nil = todas)
		var lojasResumo []uuid.UUID
		if esc == nil {
			lojasResumo = []uuid.UUID{authctx.Atual(ctx).LojaID}
		} else if esc.Filtrar {
			lojasResumo = esc.IDs
			if lojasResumo == nil {
				lojasResumo = []uuid.UUID{}
			}
		}
		resumosAtivos, err := db.ResumosAtivos(ctx, tx) // D-10: só lê o resumo depois de reconstruído e conferido (comando resumos ativar)
		if err != nil {
			return err
		}
		// PERM-05: quem tem o escopo de contas a receber restrito (só as dele, da equipe) soma só o que alcança, direto nos lançamentos: o
		// resumo por dia (D-10) é da empresa inteira e não tem dono.
		predReceber, err := acesso.Escopo(ctx, tx, acesso.DomReceber, acesso.OpVer)
		if err != nil {
			return err
		}
		lado := func(tipo string) (FinLadoResumo, decimal.Decimal, decimal.Decimal, error) {
			var l FinLadoResumo
			var tot, pago, aberto, venc, hojeV, fut decimal.Decimal
			filtro := func(col string) string {
				if comPeriodo {
					return " AND " + col + " BETWEEN $3 AND $4"
				}
				return ""
			}
			args := []any{tipo, lojasResumo}
			if comPeriodo {
				args = append(args, ini, fim)
			}
			var err error
			escopo := ""
			if tipo == Receber && predReceber.Restrito() {
				var sql string
				sql, args = predReceber.AnexarA(args, "l")
				escopo = " AND " + sql
			}
			if resumosAtivos && escopo == "" {
				err = tx.QueryRow(ctx, sqlLadoResumo()+filtro("r.vencimento"), args...).Scan(&l.Quantidade, &l.QuantidadeAberto, &tot, &pago, &aberto, &venc, &hojeV, &fut)
				if err == nil { // o resumo guarda valor_pago inteiro; a parte paga com crédito do cliente não é dinheiro novo (lista de baixas)
					var credito decimal.Decimal
					err = tx.QueryRow(ctx, `SELECT coalesce(sum(b.valor),0) FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id
						WHERE b.credito_id IS NOT NULL AND b.estornada_em IS NULL AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo = $1 AND ($2::uuid[] IS NULL OR l.loja_id = ANY($2))`+filtro("l.vencimento"), args...).Scan(&credito)
					pago = pago.Sub(credito)
				}
			} else {
				err = tx.QueryRow(ctx, `SELECT count(*)::int, count(*) FILTER (WHERE NOT s.quitado AND (`+saldoSQL+`) > 0)::int, coalesce(sum(`+totalSQL+`),0), coalesce(sum(l.valor_pago - `+pagoComCreditoSQL+`),0), coalesce(sum(`+saldoSQL+`) FILTER (WHERE NOT s.quitado),0),
						coalesce(sum(`+saldoSQL+`) FILTER (WHERE NOT s.quitado AND l.vencimento < `+hojeSQL()+`),0),
						coalesce(sum(`+saldoSQL+`) FILTER (WHERE NOT s.quitado AND l.vencimento = `+hojeSQL()+`),0),
						coalesce(sum(`+saldoSQL+`) FILTER (WHERE NOT s.quitado AND l.vencimento > `+hojeSQL()+`),0)
					FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id
					WHERE l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo = $1 AND ($2::uuid[] IS NULL OR l.loja_id = ANY($2))`+filtro("l.vencimento")+escopo,
					args...).Scan(&l.Quantidade, &l.QuantidadeAberto, &tot, &pago, &aberto, &venc, &hojeV, &fut)
			}
			l.Total, l.Quitado, l.Aberto, l.Vencido, l.VencemHoje, l.AVencer = num.S2(tot), num.S2(pago), num.S2(aberto), num.S2(venc), num.S2(hojeV), num.S2(fut)
			return l, tot, pago, err
		}
		var totR, pagoR, totP, pagoP decimal.Decimal
		if verReceber {
			if out.Receber, totR, pagoR, err = lado(Receber); err != nil {
				return err
			}
		} else {
			out.Receber = FinLadoResumo{Total: "0.00", Quitado: "0.00", Aberto: "0.00", Vencido: "0.00", VencemHoje: "0.00", AVencer: "0.00"}
		}
		if verPagar {
			if out.Pagar, totP, pagoP, err = lado(Pagar); err != nil {
				return err
			}
		} else {
			out.Pagar = FinLadoResumo{Total: "0.00", Quitado: "0.00", Aberto: "0.00", Vencido: "0.00", VencemHoje: "0.00", AVencer: "0.00"}
		}
		out.ResultadoPrevisto, out.ResultadoQuitado = num.S2(totR.Sub(totP)), num.S2(pagoR.Sub(pagoP))
		if perms.Has(ctx, "financeiro.auxiliares.ver") || (verReceber && verPagar) {
			rows, err := tx.Query(ctx, `SELECT `+contaCols+` FROM contas_bancarias c WHERE c.ativo ORDER BY c.nome`)
			if err != nil {
				return err
			}
			contas, err := pgx.CollectRows(rows, lerConta)
			if err != nil {
				return err
			}
			permitidas, restrito, err := perms.Restrito(ctx, tx)
			if err != nil {
				return err
			}
			if esc != nil && esc.Filtrar { // o painel: só as contas das lojas escolhidas
				permitidas, restrito = esc.IDs, true
			}
			total := decimal.Zero
			for _, c := range contas {
				// quem tem acesso a só algumas lojas vê as contas disponíveis em alguma delas
				if restrito && !slices.ContainsFunc(c.LojaIDs, func(l uuid.UUID) bool { return slices.Contains(permitidas, l) }) {
					continue
				}
				out.Contas = append(out.Contas, FinContaSaldo{ID: c.ID, Nome: c.Nome, Saldo: c.Saldo})
				total = total.Add(decimal.RequireFromString(c.Saldo))
			}
			out.SaldoContas = num.S2(total)
		} else {
			out.SaldoContas = "0.00"
		}
		return nil
	})
	return out, err
}
