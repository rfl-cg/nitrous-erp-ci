package agenda

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Os provedores das camadas do sistema (fase F1). Cada um faz UMA consulta por intervalo nas tabelas do módulo (nada é copiado para a
// agenda), agrupa por dia para o calendário não ficar cheio e devolve itens «dia todo» somente de leitura. A permissão da camada e o
// escopo de lojas são conferidos por quem chama (Service.Visao) e de novo aqui, para as colunas que dependem de mais de uma permissão.

// consulta monta as condições e os argumentos de uma consulta de provedor: db.Condicoes (Param guarda o argumento e devolve o `$n`,
// Raw acrescenta a condição) mais as condições comuns dos provedores.
type consulta struct{ db.Condicoes }

func (c *consulta) intervalo(col string, f Filtro) {
	c.Raw(col + " BETWEEN " + c.Param(f.De) + "::date AND " + c.Param(f.Ate) + "::date")
}

func (c *consulta) lojas(col string, f Filtro) {
	if f.FiltrarLojas {
		c.Raw(col + " = ANY(" + c.Param(f.Lojas) + ")")
	}
}

func (c *consulta) where() string { return strings.Join(c.Onde, " AND ") }

func diaTodo(dia time.Time) (time.Time, string) {
	d, _ := meiaNoite(dia.Format(time.DateOnly))
	return d, dia.Format(time.DateOnly)
}

// funcionariosDe devolve os funcionários das pessoas escolhidas (escopo Equipe).
func funcionariosDe(ctx context.Context, tx pgx.Tx, users []uuid.UUID) ([]uuid.UUID, error) {
	return db.FuncionariosDosUsuarios(ctx, tx, users)
}

func nomeCliente(c string) string {
	return fmt.Sprintf("coalesce(nullif(%[1]s.nome, ''), nullif(%[1]s.razao_social, ''), '')", c)
}

// ---------- Vendas ----------

type provedorVendas struct{}

func (provedorVendas) Camada() InfoCamada {
	return InfoCamada{CamadaVendas, "Vendas", "vendas.orcamentos.ver|vendas.vendas.ver"}
}

type linhaPedido struct {
	id      uuid.UUID
	numero  int64
	dia     time.Time
	total   decimal.Decimal
	loja    uuid.UUID
	cliente string
}

func (provedorVendas) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	var out []AgendaItem
	etapas := []struct {
		etapa, perm, tipo, coluna, numero, base, um, varios string
	}{
		{"orcamento", "vendas.orcamentos.ver", "orcamento_validade", "p.validade_ate", "p.numero_orcamento", "/orcamentos", "Orçamento nº %d vence", "%d orçamentos vencem"},
		{"venda", "vendas.vendas.ver", "venda_prazo_entrega", "p.prazo_entrega", "p.numero_venda", "/vendas", "Entrega prometida da venda nº %d", "%d vendas com entrega prometida"},
	}
	for _, e := range etapas {
		if !perms.Has(ctx, e.perm) {
			continue
		}
		c := &consulta{}
		c.Raw("p.etapa = '" + e.etapa + "'")
		c.Raw("p.deleted_at IS NULL")
		c.intervalo(e.coluna, f)
		c.lojas("p.loja_id", f)
		if e.etapa == "orcamento" {
			c.Raw("p.motivo_perda_id IS NULL")
		} else {
			c.Raw("p.situacao_venda_id IS DISTINCT FROM (SELECT situacao_entregue_id FROM entrega_config WHERE tenant_id = app_tenant())")
		}
		// «Minhas»: as que a pessoa vende (vendedor) ou criou; na «Equipe» com pessoas escolhidas, as delas.
		quem := []uuid.UUID{f.UserID}
		if f.Equipe {
			quem = f.Pessoas
		}
		if len(quem) > 0 {
			fs, err := funcionariosDe(ctx, tx, quem)
			if err != nil {
				return nil, err
			}
			c.Raw("(p.created_by = ANY(" + c.Param(quem) + ") OR p.vendedor_id = ANY(" + c.Param(fs) + "))")
		}
		rows, err := tx.Query(ctx, `SELECT p.id, coalesce(`+e.numero+`, 0), `+e.coluna+`, p.total, p.loja_id, `+nomeCliente("c")+`
			FROM pedidos p LEFT JOIN pessoas c ON c.id = p.cliente_id WHERE `+c.where()+` ORDER BY `+e.coluna+`, `+e.numero+` LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
		if err != nil {
			return nil, err
		}
		porDia := map[string][]linhaPedido{}
		for rows.Next() {
			var l linhaPedido
			if err := rows.Scan(&l.id, &l.numero, &l.dia, &l.total, &l.loja, &l.cliente); err != nil {
				rows.Close()
				return nil, err
			}
			k := l.dia.Format(time.DateOnly)
			porDia[k] = append(porDia[k], l)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		for dia, ls := range porDia {
			ini, d := diaTodo(ls[0].dia)
			soma := decimal.Zero
			for _, l := range ls {
				soma = soma.Add(l.total)
			}
			it := AgendaItem{Tipo: e.tipo, Inicio: ini, DiaTodo: true, Dia: d, Quantidade: len(ls), Total: num.S2(soma)}
			if len(ls) == 1 {
				l := ls[0]
				it.ID = fmt.Sprintf("pedido:%s:%s", l.id, e.tipo)
				it.Titulo = fmt.Sprintf(e.um, l.numero)
				it.Subtitulo = strings.TrimSpace(l.cliente + " · " + br.Reais(l.total))
				it.Link = e.base + "/" + l.id.String()
				it.LojaID = &l.loja
			} else {
				it.ID = fmt.Sprintf("%s:%s", e.tipo, dia)
				it.Titulo = fmt.Sprintf(e.varios, len(ls))
				it.Subtitulo = "Total " + br.Reais(soma)
				it.Link = e.base
			}
			out = append(out, it)
		}
	}
	return out, nil
}

// ---------- Financeiro ----------

type provedorFinanceiro struct{}

func (provedorFinanceiro) Camada() InfoCamada {
	return InfoCamada{CamadaFinanceiro, "Financeiro", "financeiro.pagar.ver|financeiro.receber.ver"}
}

func (provedorFinanceiro) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	tipos := []string{}
	if perms.Has(ctx, "financeiro.receber.ver") {
		tipos = append(tipos, "receber")
	}
	if perms.Has(ctx, "financeiro.pagar.ver") {
		tipos = append(tipos, "pagar")
	}
	if len(tipos) == 0 {
		return nil, nil
	}
	c := &consulta{}
	c.Raw("l.deleted_at IS NULL")
	c.Raw("l.cancelado_em IS NULL")
	c.Raw("l.valor_pago < l.valor + l.juros - l.desconto")
	c.Raw("l.tipo = ANY(" + c.Param(tipos) + ")")
	c.intervalo("l.vencimento", f)
	c.lojas("l.loja_id", f)
	rows, err := tx.Query(ctx, `SELECT l.vencimento, l.tipo, count(*), coalesce(sum(l.valor + l.juros - l.desconto - l.valor_pago), 0), min(l.id::text), min(l.descricao), min(l.loja_id::text)
		FROM lancamentos l WHERE `+c.where()+` GROUP BY l.vencimento, l.tipo ORDER BY l.vencimento, l.tipo LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgendaItem
	for rows.Next() {
		var dia time.Time
		var tipo, id, desc, loja string
		var n int
		var total decimal.Decimal
		if err := rows.Scan(&dia, &tipo, &n, &total, &id, &desc, &loja); err != nil {
			return nil, err
		}
		ini, d := diaTodo(dia)
		nome, base := "a receber", "/financeiro/contas-a-receber"
		if tipo == "pagar" {
			nome, base = "a pagar", "/financeiro/contas-a-pagar"
		}
		it := AgendaItem{Tipo: "vencimento_" + tipo, Inicio: ini, DiaTodo: true, Dia: d, Quantidade: n, Total: num.S2(total)}
		if n == 1 {
			it.ID = "lancamento:" + id + ":vencimento"
			it.Titulo = "Vence: " + desc
			it.Subtitulo = "Conta " + nome + " · " + br.Reais(total)
			it.Link = base + "/" + id
			if lj, err := uuid.Parse(loja); err == nil {
				it.LojaID = &lj
			}
		} else {
			it.ID = fmt.Sprintf("vencimento_%s:%s", tipo, d)
			it.Titulo = fmt.Sprintf("Vencem: %d contas %s", n, nome)
			it.Subtitulo = "Total " + br.Reais(total)
			it.Link = base
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ---------- Aniversários ----------

type provedorAniversarios struct{}

func (provedorAniversarios) Camada() InfoCamada {
	return InfoCamada{CamadaAniversarios, "Aniversários", "cadastros.clientes.ver|cadastros.funcionarios.ver"}
}

func (provedorAniversarios) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	d0, _ := meiaNoite(f.De)
	d1, _ := meiaNoite(f.Ate)
	dias := []time.Time{}
	for d := d0; !d.After(d1); d = d.AddDate(0, 0, 1) {
		dias = append(dias, d)
	}
	fontes := []struct {
		perm, tabela, filtro, rota string
	}{
		{"cadastros.clientes.ver", "pessoas", "x.papel = 'cliente' AND x.ativo", "/cadastros/clientes"},
		{"cadastros.funcionarios.ver", "funcionarios", "x.ativo", "/cadastros/funcionarios"},
	}
	type pessoa struct {
		id    uuid.UUID
		nome  string
		rota  string
		func_ bool
	}
	porDia := map[string][]pessoa{}
	for _, fo := range fontes {
		if !perms.Has(ctx, fo.perm) {
			continue
		}
		rows, err := tx.Query(ctx, `SELECT d.dia, x.id, coalesce(nullif(x.nome, ''), `+map[string]string{"pessoas": "nullif(x.razao_social, '')", "funcionarios": "''"}[fo.tabela]+`, '')
			FROM unnest($1::date[]) AS d(dia)
			JOIN `+fo.tabela+` x ON x.deleted_at IS NULL AND x.data_nascimento IS NOT NULL AND `+fo.filtro+`
			 AND extract(month FROM x.data_nascimento) = extract(month FROM d.dia) AND extract(day FROM x.data_nascimento) = extract(day FROM d.dia)
			ORDER BY d.dia, x.nome LIMIT `+strconv.Itoa(maxPorProvedor), dias)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var dia time.Time
			var p pessoa
			if err := rows.Scan(&dia, &p.id, &p.nome); err != nil {
				rows.Close()
				return nil, err
			}
			p.rota, p.func_ = fo.rota, fo.tabela == "funcionarios"
			k := dia.Format(time.DateOnly)
			porDia[k] = append(porDia[k], p)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	var out []AgendaItem
	for k, ps := range porDia {
		dia := br.DataISOOu(k, time.Time{})
		ini, d := diaTodo(dia)
		it := AgendaItem{Tipo: "aniversario", Inicio: ini, DiaTodo: true, Dia: d, Quantidade: len(ps)}
		if len(ps) == 1 {
			p := ps[0]
			it.ID = "aniversario:" + p.id.String()
			it.Titulo = "Aniversário: " + p.nome
			it.Subtitulo = map[bool]string{true: "Funcionário", false: "Cliente"}[p.func_]
			it.Link = p.rota
			if !p.func_ {
				it.Link = p.rota + "/" + p.id.String()
			}
		} else {
			nomes := make([]string, 0, 3)
			for i, p := range ps {
				if i < 3 {
					nomes = append(nomes, p.nome)
				}
			}
			it.ID = "aniversarios:" + d
			it.Titulo = fmt.Sprintf("Aniversários: %d pessoas", len(ps))
			it.Subtitulo = strings.Join(nomes, ", ")
			if len(ps) > 3 {
				it.Subtitulo += fmt.Sprintf(" e mais %d", len(ps)-3)
			}
			it.Link = "/cadastros/clientes"
		}
		out = append(out, it)
	}
	return out, nil
}

// ---------- Entregas (LX-07) ----------

type provedorEntregas struct{}

func (provedorEntregas) Camada() InfoCamada {
	return InfoCamada{CamadaEntregas, "Entregas", "vendas.entregas.ver"}
}

func (provedorEntregas) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	c := &consulta{}
	c.Raw("e.status <> 'cancelada'")
	c.Raw("(coalesce(e.saiu_em, e.created_at) AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN " + c.Param(f.De) + "::date AND " + c.Param(f.Ate) + "::date")
	c.lojas("e.loja_id", f)
	// Quem só vê as próprias entregas (entregador, sem a de gestão) enxerga só a carga que leva; o gestor em «Minhas» também só as dele.
	if f.Equipe && len(f.Pessoas) > 0 {
		c.Raw("fn.user_id = ANY(" + c.Param(f.Pessoas) + ")")
	} else if !f.Equipe {
		c.Raw("fn.user_id = " + c.Param(f.UserID))
	}
	rows, err := tx.Query(ctx, `SELECT e.id, e.numero, e.status, e.loja_id, fn.nome, (coalesce(e.saiu_em, e.created_at) AT TIME ZONE 'America/Sao_Paulo')::date,
			(SELECT count(*) FROM entrega_paradas pa WHERE pa.entrega_id = e.id)
		FROM entregas e JOIN funcionarios fn ON fn.id = e.entregador_id WHERE `+c.where()+` ORDER BY 6, e.numero LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgendaItem
	for rows.Next() {
		var id, loja uuid.UUID
		var numero int64
		var status, nome string
		var dia time.Time
		var paradas int
		if err := rows.Scan(&id, &numero, &status, &loja, &nome, &dia, &paradas); err != nil {
			return nil, err
		}
		ini, d := diaTodo(dia)
		estado := map[string]string{"separando": "separando", "pronta": "pronta", "em_rota": "em rota", "concluida": "concluída"}[status]
		out = append(out, AgendaItem{ID: "entrega:" + id.String(), Tipo: "entrega", Titulo: fmt.Sprintf("Entrega nº %d · %s", numero, nome),
			Subtitulo: subtituloEntrega(paradas, estado), Inicio: ini, DiaTodo: true, Dia: d, LojaID: &loja, Quantidade: 1, Link: "/vendas/entregas",
			Concluido: status == "concluida"})
	}
	return out, rows.Err()
}

// ---------- Visitas (LX-05) ----------

type provedorVisitas struct{}

func (provedorVisitas) Camada() InfoCamada {
	return InfoCamada{CamadaVisitas, "Visitas", "rotas.ver|rotas.visitar"}
}

func (provedorVisitas) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	c := &consulta{}
	c.Raw("r.cancelada_em IS NULL")
	c.intervalo("r.data", f)
	c.lojas("r.loja_id", f)
	// Quem só tem «fazer a própria rota» (rotas.visitar) vê só a sua, mesmo na «Equipe»; o escopo «visitas» da empresa (PERM-06) pode
	// estender a visão à equipe ou encolhê-la.
	pred, err := acesso.Escopo(ctx, tx, acesso.DomVisitas, acesso.OpVer)
	if err != nil {
		return nil, err
	}
	switch {
	case f.Equipe && pred.Restrito():
		c.Raw("v.user_id = ANY(" + c.Param(pessoasNoEscopo(f.Pessoas, pred, f.UserID)) + ")")
	case f.Equipe:
		if len(f.Pessoas) > 0 {
			c.Raw("v.user_id = ANY(" + c.Param(f.Pessoas) + ")")
		}
	default:
		c.Raw("v.user_id = " + c.Param(f.UserID))
	}
	rows, err := tx.Query(ctx, `SELECT r.id, r.data, r.nome, r.loja_id, v.nome,
			(SELECT count(*) FROM rotas_visita_paradas pa WHERE pa.rota_id = r.id),
			(SELECT count(*) FROM visitas vi WHERE vi.rota_id = r.id)
		FROM rotas_visita r JOIN funcionarios v ON v.id = r.vendedor_id WHERE `+c.where()+` ORDER BY r.data, v.nome LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgendaItem
	for rows.Next() {
		var id, loja uuid.UUID
		var dia time.Time
		var nome, vendedor string
		var paradas, feitas int
		if err := rows.Scan(&id, &dia, &nome, &loja, &vendedor, &paradas, &feitas); err != nil {
			return nil, err
		}
		ini, d := diaTodo(dia)
		titulo := "Rota de visitas · " + vendedor
		if nome != "" {
			titulo = nome + " · " + vendedor
		}
		out = append(out, AgendaItem{ID: "rota_visita:" + id.String(), Tipo: "rota_visita", Titulo: titulo,
			Subtitulo: subtituloRota(paradas, feitas), Inicio: ini, DiaTodo: true, Dia: d, LojaID: &loja, Quantidade: 1, Link: "/vendas/rotas-visita",
			Concluido: paradas > 0 && feitas >= paradas})
	}
	return out, rows.Err()
}

// ---------- Estoque ----------

// provedorEstoque mostra os lotes com saldo que vencem no intervalo (OE-26) e as contagens de estoque abertas (LX-08). A contagem não
// tem data marcada: ela aparece no dia em que foi iniciada e, se segue aberta, também em hoje (para não ficar esquecida). Cada parte
// exige a própria permissão: lotes, «estoque.movimentacoes.ver»; contagens, «estoque.contagens.ver».
type provedorEstoque struct{}

func (provedorEstoque) Camada() InfoCamada {
	return InfoCamada{CamadaEstoque, "Estoque", "estoque.movimentacoes.ver|estoque.contagens.ver"}
}

func (provedorEstoque) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	var out []AgendaItem
	if perms.Has(ctx, "estoque.movimentacoes.ver") {
		lotes, err := lotesQueVencem(ctx, tx, f)
		if err != nil {
			return nil, err
		}
		out = append(out, lotes...)
	}
	if perms.Has(ctx, "estoque.contagens.ver") {
		cs, err := contagensAbertas(ctx, tx, f)
		if err != nil {
			return nil, err
		}
		out = append(out, cs...)
	}
	return out, nil
}

// contagensAbertas devolve as contagens abertas (LX-08) agrupadas por dia: o dia em que foram iniciadas ou, se começaram antes de
// hoje e seguem abertas, hoje. Só das lojas a que a pessoa tem acesso.
func contagensAbertas(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	c := &consulta{}
	c.Raw("c.status = 'aberta'")
	dia := "GREATEST((c.iniciada_em AT TIME ZONE 'America/Sao_Paulo')::date, " + c.Param(br.Hoje()) + "::date)"
	c.Raw(dia + " BETWEEN " + c.Param(f.De) + "::date AND " + c.Param(f.Ate) + "::date")
	c.lojas("c.loja_id", f)
	rows, err := tx.Query(ctx, `SELECT `+dia+`, c.id, c.numero, c.nome, l.nome
		FROM contagens c JOIN lojas l ON l.id = c.loja_id
		WHERE `+c.where()+` ORDER BY 1, c.iniciada_em LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type contagem struct {
		id         uuid.UUID
		numero     int64
		nome, loja string
	}
	porDia := map[string][]contagem{}
	for rows.Next() {
		var d time.Time
		var ct contagem
		if err := rows.Scan(&d, &ct.id, &ct.numero, &ct.nome, &ct.loja); err != nil {
			return nil, err
		}
		k := d.Format(time.DateOnly)
		porDia[k] = append(porDia[k], ct)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var idsContagem []uuid.UUID
	for _, cs := range porDia {
		for _, ct := range cs {
			idsContagem = append(idsContagem, ct.id)
		}
	}
	ciclicas, err := titulosCiclicos(ctx, tx, idsContagem)
	if err != nil {
		return nil, err
	}
	chaves := make([]string, 0, len(porDia))
	for k := range porDia {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	var out []AgendaItem
	for _, k := range chaves {
		cs := porDia[k]
		d := br.DataISOOu(k, time.Time{})
		ini, dstr := diaTodo(d)
		it := AgendaItem{Tipo: "contagem_aberta", Inicio: ini, DiaTodo: true, Dia: dstr, Quantidade: len(cs), Link: "/estoque/contagens"}
		if len(cs) == 1 {
			it.ID = "contagem:" + cs[0].id.String()
			it.Titulo = "Contagem aberta: " + cs[0].nome
			if t, ok := ciclicas[cs[0].id]; ok {
				it.Titulo = t
			}
			it.Subtitulo = fmt.Sprintf("Nº %d · %s", cs[0].numero, cs[0].loja)
			it.Link = "/estoque/contagens/" + cs[0].id.String()
		} else {
			it.ID = "contagens:" + dstr
			it.Titulo = fmt.Sprintf("%d contagens abertas", len(cs))
			it.Subtitulo = cs[0].nome + fmt.Sprintf(" e mais %d", len(cs)-1)
		}
		out = append(out, it)
	}
	return out, nil
}

func lotesQueVencem(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	c := &consulta{}
	c.Raw("l.validade IS NOT NULL")
	c.intervalo("l.validade", f)
	c.Raw("i.deleted_at IS NULL")
	c.Raw("ll.atual > 0")
	c.lojas("ll.loja_id", f)
	rows, err := tx.Query(ctx, `SELECT l.validade, l.id, l.codigo, i.nome, sum(ll.atual)
		FROM item_lotes l JOIN itens i ON i.id = l.item_id JOIN item_lote_lojas ll ON ll.lote_id = l.id
		WHERE `+c.where()+` GROUP BY l.validade, l.id, l.codigo, i.nome ORDER BY l.validade, i.nome LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type lote struct{ id, codigo, item string }
	porDia := map[string][]lote{}
	for rows.Next() {
		var dia time.Time
		var l lote
		var saldo decimal.Decimal
		var id uuid.UUID
		if err := rows.Scan(&dia, &id, &l.codigo, &l.item, &saldo); err != nil {
			return nil, err
		}
		l.id = id.String()
		k := dia.Format(time.DateOnly)
		porDia[k] = append(porDia[k], l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []AgendaItem
	chaves := make([]string, 0, len(porDia))
	for k := range porDia {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	for _, k := range chaves {
		ls := porDia[k]
		dia := br.DataISOOu(k, time.Time{})
		ini, d := diaTodo(dia)
		it := AgendaItem{Tipo: "lote_vence", Inicio: ini, DiaTodo: true, Dia: d, Quantidade: len(ls), Link: "/estoque/lotes"}
		if len(ls) == 1 {
			it.ID = "lote:" + ls[0].id + ":validade"
			it.Titulo = "Lote vence: " + ls[0].item
			it.Subtitulo = "Lote " + ls[0].codigo
		} else {
			it.ID = "lotes:" + d
			it.Titulo = fmt.Sprintf("Vencem: %d lotes", len(ls))
			it.Subtitulo = ls[0].item
			if len(ls) > 1 {
				it.Subtitulo += fmt.Sprintf(" e mais %d", len(ls)-1)
			}
		}
		out = append(out, it)
	}
	return out, nil
}

// subtituloEntrega: «1 parada · pronta», «3 paradas · em rota».
func subtituloEntrega(paradas int, estado string) string {
	return texto.Plural(paradas, "parada", "paradas") + " · " + estado
}

// subtituloRota: «1 cliente · 1 visitado», «5 clientes · 2 visitados».
func subtituloRota(paradas, feitas int) string {
	return texto.Plural(paradas, "cliente", "clientes") + " · " + texto.Plural(feitas, "visitado", "visitados")
}
