package painel

import (
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal/calendario"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

func (c *contexto) lojasArg() []uuid.UUID {
	if !c.filtrar {
		return nil
	}
	if c.lojas == nil {
		return []uuid.UUID{}
	}
	return c.lojas
}

// Funil: dos orçamentos do período (data do orçamento), quantos viraram venda e quantos já foram pagos. Recusados
// (situação de orçamento cancelada, recusada ou perdida) e vencidos (validade em dias já passou) ficam ao lado.
func runFunil(s *Service, c *contexto) (any, error) {
	var vendedor *uuid.UUID
	if v := c.vendedor(); v != "" {
		id := uuid.MustParse(v)
		vendedor = &id
	}
	var nO, nV, nP, nR, nX int
	var vO, vV, vP, vR, vX decimal.Decimal
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		// PERM-05: o funil conta só os orçamentos que a pessoa alcança (os argumentos do escopo vêm depois do $5).
		args := []any{c.de, c.ate, c.lojasArg(), vendedor, br.Hoje()}
		pred, err := acesso.Escopo(c.ctx, tx, acesso.DomOrcamentos, acesso.OpVer)
		if err != nil {
			return err
		}
		escopo, args := pred.AnexarA(args, "p")
		if escopo != "" {
			escopo = " AND " + escopo
		}
		return tx.QueryRow(c.ctx, `WITH o AS (
			SELECT p.total, (p.etapa = 'venda') virou,
				coalesce((SELECT so.nome ~* '^(cancel|recus|perdid)' FROM situacoes_pedido so WHERE so.id = p.situacao_orcamento_id), false) recusado,
				(p.etapa = 'venda'
					AND EXISTS (SELECT 1 FROM lancamentos l WHERE l.origem = 'venda' AND l.origem_id = p.id AND l.deleted_at IS NULL AND l.cancelado_em IS NULL)
					AND NOT EXISTS (SELECT 1 FROM lancamentos l JOIN situacoes_financeiro sf ON sf.id = l.situacao_id
						WHERE l.origem = 'venda' AND l.origem_id = p.id AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND NOT sf.quitado)) paga,
				(p.etapa = 'orcamento' AND p.validade ~ '^\s*\d+' AND p.data_orcamento + (substring(p.validade from '\d+'))::int < $5::date) vencido
			FROM pedidos p
			WHERE p.deleted_at IS NULL AND p.numero_orcamento IS NOT NULL AND p.data_orcamento BETWEEN $1::date AND $2::date
				AND ($3::uuid[] IS NULL OR p.loja_id = ANY($3)) AND ($4::uuid IS NULL OR p.vendedor_id = $4)`+escopo+`)
			SELECT count(*)::int, coalesce(sum(total), 0),
				count(*) FILTER (WHERE virou)::int, coalesce(sum(total) FILTER (WHERE virou), 0),
				count(*) FILTER (WHERE paga)::int, coalesce(sum(total) FILTER (WHERE paga), 0),
				count(*) FILTER (WHERE recusado AND NOT virou)::int, coalesce(sum(total) FILTER (WHERE recusado AND NOT virou), 0),
				count(*) FILTER (WHERE vencido AND NOT recusado)::int, coalesce(sum(total) FILTER (WHERE vencido AND NOT recusado), 0)
			FROM o`, args...).Scan(&nO, &vO, &nV, &vV, &nP, &vP, &nR, &vR, &nX, &vX)
	})
	if err != nil {
		return nil, err
	}
	return PainelFunil{
		Etapas: []PainelEtapaFunil{
			{ID: "orcamento", Rotulo: "Orçamentos", Quantidade: nO, Valor: s2(vO)},
			{ID: "venda", Rotulo: "Vendas", Quantidade: nV, Valor: s2(vV)},
			{ID: "paga", Rotulo: "Pagas", Quantidade: nP, Valor: s2(vP)},
		},
		Recusados: PainelContagem{Quantidade: nR, Valor: s2(vR)},
		Vencidos:  PainelContagem{Quantidade: nX, Valor: s2(vX)},
	}, nil
}

func runEstoque(s *Service, c *contexto) (any, error) {
	f := itens.Filtro{SituacaoEstoque: c.opt("lista", "abaixo_minimo"), Ativo: "true", Sort: "estoque", PerPage: topo(c), Page: 1}
	if c.filtrar {
		f.Lojas = c.lojas // o estoque soma só as lojas escolhidas (já conferidas contra as do usuário)
		if f.Lojas == nil {
			f.Lojas = []uuid.UUID{}
		}
		if len(c.lojas) == 1 {
			f.LojaID = c.lojas[0].String()
		}
	}
	lista, total, err := s.ite.Listar(c.ctx, itens.Produto, f)
	if err != nil {
		return nil, err
	}
	out := PainelLista{Itens: []PainelItemLista{}, Total: total}
	for _, it := range lista {
		out.Itens = append(out.Itens, PainelItemLista{ID: it.ID.String(), Titulo: it.Nome, Subtitulo: "Mínimo " + it.Minimo, Valor: it.Estoque, Situacao: f.SituacaoEstoque, FotoID: it.FotoID})
	}
	return out, nil
}

func runNotas(s *Service, c *contexto) (any, error) {
	rotulos := map[string]string{"rascunho": "Rascunho", "aberta": "Rascunho", "enviando": "Enviando", "autorizada": "Autorizadas", "aprovada": "Autorizadas",
		"cancelada": "Canceladas", "rejeitada": "Rejeitadas", "reprovada": "Rejeitadas", "denegada": "Denegadas", "inutilizada": "Inutilizadas"}
	contagem := map[string]int{}
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		for _, t := range []struct{ tabela, perm string }{{"notas_fiscais", "fiscal.notas.ver"}, {"notas_servico", "fiscal.nfse.ver"}} {
			if !perms.Has(c.ctx, t.perm) {
				continue
			}
			rows, err := tx.Query(c.ctx, `SELECT status, count(*)::int FROM `+t.tabela+` WHERE deleted_at IS NULL
				AND (created_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN $1::date AND $2::date AND ($3::uuid[] IS NULL OR loja_id = ANY($3)) GROUP BY status`, c.de, c.ate, c.lojasArg())
			if err != nil {
				return err
			}
			for rows.Next() {
				var st string
				var n int
				if err := rows.Scan(&st, &n); err != nil {
					rows.Close()
					return err
				}
				r := rotulos[st]
				if r == "" {
					r = st
				}
				contagem[r] += n
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := PainelRanking{Formato: "numero", Itens: []PainelItemRanking{}}
	total := 0
	for r, n := range contagem {
		out.Itens = append(out.Itens, PainelItemRanking{Rotulo: r, Valor: strconv.Itoa(n)})
		total += n
	}
	sort.Slice(out.Itens, func(i, j int) bool {
		a, b := num.DecOuZero(out.Itens[i].Valor), num.DecOuZero(out.Itens[j].Valor)
		if !a.Equal(b) {
			return a.GreaterThan(b)
		}
		return out.Itens[i].Rotulo < out.Itens[j].Rotulo
	})
	out.Total = strconv.Itoa(total)
	return out, nil
}

// Aniversariantes: clientes ativos (pessoa física) que fazem aniversário de hoje até daqui a 6 dias.
func runAniversariantes(s *Service, c *contexto) (any, error) {
	h := s.hoje()
	dias := make([]string, 7)
	for i := range dias {
		dias[i] = h.AddDate(0, 0, i).Format("01-02")
	}
	out := PainelLista{Itens: []PainelItemLista{}}
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		// A posição do «MM-DD» na janela de 7 dias é a ordem do próximo aniversário (já cuida da virada do ano); o total
		// conta todos, não só os 10 que voltam.
		// PERM-05: só os aniversariantes da carteira da pessoa, se a empresa ligou o escopo de clientes.
		args := []any{dias}
		pred, err := acesso.Escopo(c.ctx, tx, acesso.DomClientes, acesso.OpVer)
		if err != nil {
			return err
		}
		escopo, args := pred.AnexarA(args, "pessoas")
		if escopo != "" {
			escopo = " AND " + escopo
		}
		rows, err := tx.Query(c.ctx, `SELECT id::text, coalesce(nullif(nome, ''), razao_social, '') AS nome, data_nascimento, count(*) OVER () FROM pessoas
			WHERE papel = 'cliente' AND tipo_pessoa = 'PF' AND ativo AND deleted_at IS NULL AND data_nascimento IS NOT NULL
				AND to_char(data_nascimento, 'MM-DD') = ANY($1)`+escopo+`
			ORDER BY array_position($1, to_char(data_nascimento, 'MM-DD')), nome, id LIMIT 10`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, nome string
			var nasc time.Time
			if err := rows.Scan(&id, &nome, &nasc, &out.Total); err != nil {
				return err
			}
			quando := time.Date(h.Year(), nasc.Month(), nasc.Day(), 0, 0, 0, 0, time.UTC)
			if quando.Before(h) { // virada do ano
				quando = quando.AddDate(1, 0, 0)
			}
			out.Itens = append(out.Itens, PainelItemLista{ID: id, Titulo: nome, Subtitulo: fmt.Sprintf("Faz %d anos", quando.Year()-nasc.Year()), Data: quando.Format("2006-01-02")})
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Cadastros: cada contador só aparece para quem pode ver aquele cadastro.
func runCadastros(s *Service, c *contexto) (any, error) {
	var out PainelCadastros
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		conta := func(perm, sql string, dest **int, args ...any) error {
			if !perms.Has(c.ctx, perm) {
				return nil
			}
			var n int
			if err := tx.QueryRow(c.ctx, sql, args...).Scan(&n); err != nil {
				return err
			}
			*dest = &n
			return nil
		}
		// PERM-05: o contador de clientes conta só a carteira que a pessoa alcança.
		cc := db.NovasCondicoes("papel = 'cliente'", "deleted_at IS NULL")
		pred, err := acesso.Escopo(c.ctx, tx, acesso.DomClientes, acesso.OpVer)
		if err != nil {
			return err
		}
		pred.Aplicar(cc, "pessoas")
		if err := conta("cadastros.clientes.ver", `SELECT count(*)::int FROM pessoas `+cc.Clausula(), &out.Clientes, cc.Args...); err != nil {
			return err
		}
		if err := conta("cadastros.fornecedores.ver", `SELECT count(*)::int FROM pessoas WHERE papel = 'fornecedor' AND deleted_at IS NULL`, &out.Fornecedores); err != nil {
			return err
		}
		return conta("cadastros.funcionarios.ver", `SELECT count(*)::int FROM funcionarios WHERE deleted_at IS NULL`, &out.Funcionarios)
	})
	return out, err
}

var todosAtalhos = []struct{ id, rotulo, rota, perm string }{
	{"nova_venda", "Nova venda", "/vendas/novo", "vendas.vendas.criar"},
	{"novo_orcamento", "Novo orçamento", "/orcamentos/novo", "vendas.orcamentos.criar"},
	{"novo_cliente", "Novo cliente", "/cadastros/clientes/novo", "cadastros.clientes.criar"},
	{"conta_receber", "Nova conta a receber", "/financeiro/contas-a-receber/novo", "financeiro.receber.criar"},
	{"conta_pagar", "Nova conta a pagar", "/financeiro/contas-a-pagar/novo", "financeiro.pagar.criar"},
	{"nova_nfse", "Nova NFS-e", "/fiscal/nfse/novo", "fiscal.nfse.criar"},
}

func runAtalhos(s *Service, c *contexto) (any, error) {
	out := PainelAtalhos{Atalhos: []PainelAtalho{}}
	for _, a := range todosAtalhos {
		if perms.Has(c.ctx, a.perm) {
			out.Atalhos = append(out.Atalhos, PainelAtalho{ID: a.id, Rotulo: a.rotulo, Rota: a.rota})
		}
	}
	return out, nil
}

// runAgendaHoje mostra o dia da pessoa logada na Agenda: os próximos itens e os contadores de tarefas, retornos e atrasados.
func runAgendaHoje(s *Service, c *contexto) (any, error) {
	out := PainelLista{Itens: []PainelItemLista{}}
	if s.agenda == nil {
		return out, nil
	}
	h, err := s.agenda.Hoje(c.ctx)
	if err != nil {
		return nil, err
	}
	for _, it := range h.Proximos {
		valor := ""
		if !it.DiaTodo {
			valor = it.Inicio.In(br.Fuso).Format("15:04")
		}
		out.Itens = append(out.Itens, PainelItemLista{ID: it.ID, Titulo: it.Titulo, Subtitulo: it.Subtitulo, Valor: valor, Data: it.Dia, Situacao: it.Camada})
	}
	out.Total, out.Atrasados, out.Tarefas, out.Retornos = h.ItensHoje, h.Atrasados, h.TarefasAbertas, h.RetornosAbertos
	return out, nil
}

// obrigacoesNoCartao é quantas obrigações o cartão «Próximas obrigações» mostra.
const obrigacoesNoCartao = 6

// runObrigacoes (FIS-03): as próximas obrigações fiscais dos 30 dias seguintes, pelo regime de cada loja do acesso. Mesmo cálculo da
// camada «Obrigações» da Agenda e do MCP (fiscal/calendario); só leitura.
func runObrigacoes(s *Service, c *contexto) (any, error) {
	h := hoje()
	de, ate := h.Format(time.DateOnly), h.AddDate(0, 0, 30).Format(time.DateOnly)
	out := PainelLista{Itens: []PainelItemLista{}}
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		lojas, err := calendario.LojasDoAcesso(c.ctx, tx, c.lojasArg(), c.filtrar)
		if err != nil {
			return err
		}
		todas := calendario.ParaLojas(lojas, de, ate)
		out.Total = len(todas)
		for i, o := range todas {
			if i == obrigacoesNoCartao {
				break
			}
			sub := o.Loja
			if o.Ajustada {
				sub += " · dia útil"
			}
			out.Itens = append(out.Itens, PainelItemLista{ID: o.Regra + ":" + o.LojaID.String() + ":" + o.Competencia, Titulo: o.Titulo, Subtitulo: sub, Data: o.Data})
		}
		return nil
	})
	return out, err
}

// LX-18. Paráfrases próprias de textos bíblicos de domínio público.
func runVersiculo(s *Service, _ *contexto) (any, error) {
	passagens := [...]PainelItemLista{
		{Titulo: "Quem espalha a paz é feliz, pois será chamado filho de Deus.", Subtitulo: "Mateus 5:9"},
		{Titulo: "Que o amor guie tudo o que vocês fizerem.", Subtitulo: "1 Coríntios 16:14"},
		{Titulo: "Uma resposta gentil acalma a raiva. Palavras duras alimentam a ira.", Subtitulo: "Provérbios 15:1"},
		{Titulo: "Tratem as pessoas como gostariam de ser tratados.", Subtitulo: "Lucas 6:31"},
		{Titulo: "Carreguem juntos o peso uns dos outros; assim vocês seguem o ensino de Cristo.", Subtitulo: "Gálatas 6:2"},
		{Titulo: "Este dia é obra do Senhor. Vamos celebrá-lo com alegria!", Subtitulo: "Salmos 118:24"},
		{Titulo: "Celebrem com quem celebra e chorem com quem chora.", Subtitulo: "Romanos 12:15"},
	}
	// hoje entrega a data civil de Brasília à meia-noite UTC.
	dia := s.hoje().Unix() / 86400
	return PainelLista{Itens: []PainelItemLista{passagens[dia%int64(len(passagens))]}, Total: 1}, nil
}
