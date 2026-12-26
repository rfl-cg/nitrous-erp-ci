package relatorios

import (
	"context"
	"math"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/db"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/ciclo"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

// Carteira em risco (LX-04): por cliente, o ciclo típico de compra (mediana dos intervalos entre as últimas vendas), os dias
// desde a última compra e o nível de risco. Uma função só calcula (CicloMediano, NivelDeRisco, ValorEmRisco): o relatório, a
// tela «Parou de comprar», o selo da ficha do cliente, o painel e o MCP leem o mesmo resultado.
//
// A conta de intervalos vive em platform/ciclo (IntervalosDias, Mediana, Media). O CRM de campo (rotas/crm2_sugestao.go, branch
// etapa-crm/crm-f2-vender-mais) calcula o ciclo POR ITEM com a média; na integração do lote ele troca o `ciclo()` por
// ciclo.Media(ciclo.IntervalosDias(datas)). Aqui o ciclo é do cliente e usa a mediana, que não se deixa levar por uma compra fora do ritmo.

const (
	RelatorioCarteiraID = "carteira-em-risco"
	// CarteiraPedidos é quantas das últimas vendas entram no ciclo (até CarteiraPedidos-1 intervalos).
	CarteiraPedidos = 6
	// CarteiraJanelaDias é até onde o histórico olha para trás; cliente sem compra há mais que isso sai da lista.
	CarteiraJanelaDias = 730
	// carteira*: limiares do nível, em múltiplos do ciclo.
	carteiraAtencao    = 1.5
	carteiraRisco      = 2.0
	carteiraPerdido    = 3.0
	carteiraMaxCompras = 12
	// carteiraMinIntervalos: com menos de dois intervalos (três compras em dias diferentes) o cliente não tem ciclo e fica fora.
	carteiraMinIntervalos = 2
	carteiraPerdidoD      = 180 // dias sem comprar a partir dos quais o cliente é «perdido», qualquer que seja o ciclo
)

const (
	NivelAtencao = "atencao"
	NivelRisco   = "risco"
	NivelPerdido = "perdido"
)

var nivelRotulo = map[string]string{NivelAtencao: "Atenção", NivelRisco: "Risco", NivelPerdido: "Perdido"}
var nivelPeso = map[string]int{"": 0, NivelAtencao: 1, NivelRisco: 2, NivelPerdido: 3}

var PermsCarteira = []string{"relatorios.vendas.ver", "vendas.vendas.ver"}

// CicloMediano devolve a mediana dos intervalos, em dias, entre as datas de compra (várias compras no mesmo dia contam uma
// vez; conta em platform/ciclo, a mesma do CRM de campo). Precisa de ao menos três datas diferentes (dois intervalos): com
// duas só há um intervalo, e um intervalo não é ritmo. Sem isso não há ciclo (ok=false). O ciclo mínimo é 1 dia.
func CicloMediano(datas []time.Time) (float64, bool) {
	iv := ciclo.IntervalosDias(datas)
	if len(iv) < carteiraMinIntervalos {
		return 0, false
	}
	return math.Max(ciclo.Mediana(iv), 1), true
}

// NivelDeRisco classifica o cliente: atenção a partir de 1,5× o ciclo, risco a partir de 2×, perdido a partir de 3× ou com
// mais de 180 dias sem comprar. Vazio = no ritmo. O corte fixo de 180 dias vale mesmo para quem compra a cada 4 ou 6 meses
// (decisão do LUXUS, plano LX-04): esse cliente aparece como perdido no 181º dia, e o ajuste é só tirar `|| dias > carteiraPerdidoD`.
func NivelDeRisco(dias int, ciclo float64) string {
	if ciclo <= 0 {
		return ""
	}
	r := float64(dias) / ciclo
	switch {
	case r >= carteiraPerdido || dias > carteiraPerdidoD:
		return NivelPerdido
	case r >= carteiraRisco:
		return NivelRisco
	case r >= carteiraAtencao:
		return NivelAtencao
	}
	return ""
}

// ValorEmRisco é o ticket médio × as compras que já deveriam ter acontecido desde a última (dias ÷ ciclo, para baixo, de 1 a
// carteiraMaxCompras: um ano de compras no ritmo de um mês, para um cliente sumido há anos não inflar o total).
func ValorEmRisco(ticket decimal.Decimal, dias int, ciclo float64) decimal.Decimal {
	if ciclo <= 0 {
		return decimal.Zero
	}
	perdidas := math.Min(carteiraMaxCompras, math.Max(1, math.Floor(float64(dias)/ciclo)))
	return ticket.Mul(decimal.NewFromFloat(perdidas)).Round(2)
}

// CarteiraItem é um cliente da carteira com o seu nível de risco.
type CarteiraItem struct {
	ClienteID     uuid.UUID  `json:"cliente_id"`
	Cliente       string     `json:"cliente"`
	Celular       string     `json:"celular" doc:"Para o WhatsApp" sensivel:"contato"`
	Telefone      string     `json:"telefone" sensivel:"contato"`
	Loja          string     `json:"loja" doc:"Loja da última compra"`
	VendedorID    *uuid.UUID `json:"vendedor_id" doc:"Vendedor da carteira (cadastro do cliente)"`
	Vendedor      string     `json:"vendedor"`
	UltimaVendaID uuid.UUID  `json:"ultima_venda_id" doc:"Venda da última compra (base do «Refazer pedido»: POST /vendas/{id}/recompra)"`
	UltimaCompra  string     `json:"ultima_compra" doc:"AAAA-MM-DD"`
	Dias          int        `json:"dias" doc:"Dias desde a última compra"`
	Compras       int        `json:"compras" doc:"Vendas consideradas no ciclo (as últimas 6)"`
	CicloDias     string     `json:"ciclo_dias" doc:"Mediana dos intervalos entre as compras, em dias"`
	Razao         string     `json:"razao" doc:"Dias sem comprar ÷ ciclo"`
	Ticket        string     `json:"ticket" doc:"Ticket médio das vendas consideradas"`
	ValorEmRisco  string     `json:"valor_em_risco" doc:"Ticket médio × compras esperadas e não feitas"`
	Nivel         string     `json:"nivel" enum:"atencao,risco,perdido,"`
}

type CarteiraResumo struct {
	Atencao      int    `json:"atencao"`
	Risco        int    `json:"risco"`
	Perdido      int    `json:"perdido"`
	ValorEmRisco string `json:"valor_em_risco"`
}

type CarteiraResultado struct {
	Resumo  CarteiraResumo `json:"resumo"`
	Itens   []CarteiraItem `json:"itens"`
	Total   int            `json:"total"`
	Page    int            `json:"page"`
	PerPage int            `json:"per_page"`
	// ImpressaoControlada (PRINT-02): como no relatório; a tela imprime pelo GET /relatorios/carteira-em-risco/impressao.
	ImpressaoControlada bool `json:"impressao_controlada,omitempty" required:"false" doc:"A impressão exige autorização prévia (GET /relatorios/carteira-em-risco/impressao)"`
}

// FiltroCarteira são os filtros da carteira em risco. Nivel vazio = atenção, risco e perdido.
type FiltroCarteira struct {
	VendedorID string
	LojaID     string // um id, «todas» ou vazio (a loja ativa)
	Nivel      string
	ClienteID  string
	Sort       string
	Desc       bool
	Page       int
	PerPage    int
}

func nivelValido(n string) bool { return n == "" || nivelPeso[n] > 0 }

// carteira lê as vendas dos últimos CarteiraJanelaDias dias e devolve os clientes fora do ritmo (ordem: valor em risco, do maior).
func carteira(ctx context.Context, tx pgx.Tx, f map[string]string, lojas []uuid.UUID, filtrarLojas bool) ([]CarteiraItem, error) {
	hojeS := br.Hoje()
	hoje, _ := br.DataISO(hojeS)
	b := db.NovasCondicoes().ComArgs(hojeS, CarteiraJanelaDias, CarteiraPedidos)
	b.Raw("p.deleted_at IS NULL AND " + vendas.CondicaoEtapaVendaSQL + " AND s.lanca_financeiro AND p.data_venda <= $1::date AND p.data_venda >= $1::date - $2::int")
	if err := aplicarEscopo(ctx, tx, b, acesso.DomVendas, "p"); err != nil { // PERM-05: a carteira em risco herda o escopo das vendas
		return nil, err
	}
	if v := f["cliente_id"]; v != "" {
		b.Add("p.cliente_id = ?", v)
	}
	if v := f["vendedor_id"]; v != "" {
		if err := confereTexto(ctx, tx, v, "vendedor_id"); err != nil {
			return nil, err
		}
	}
	vendedor := f["vendedor_id"]
	vcond := ""
	if filtrarLojas { // a loja é a da última venda do cliente; o ciclo olha as vendas de todas as lojas
		vcond += " AND a.loja_id = ANY(" + b.Param(lojas) + "::uuid[])"
	}
	if vendedor != "" {
		vcond += " AND cl.vendedor_id = " + b.Param(vendedor)
	}
	args := b.Args
	rows, err := tx.Query(ctx, `WITH v AS (
			SELECT p.cliente_id,p.id,p.data_venda,p.total,p.loja_id,
				row_number() OVER (PARTITION BY p.cliente_id ORDER BY p.data_venda DESC,p.created_at DESC,p.id DESC) rn
			FROM pedidos p JOIN situacoes_pedido s ON s.id=p.situacao_venda_id
			WHERE `+strings.Join(b.Onde, " AND ")+`
		), agg AS (
			SELECT cliente_id,array_agg(data_venda ORDER BY rn) datas,avg(total) ticket,count(*)::int compras,(array_agg(loja_id ORDER BY rn))[1] loja_id,(array_agg(id ORDER BY rn))[1] venda_id
			FROM v WHERE rn <= $3::int GROUP BY cliente_id
		)
		SELECT a.cliente_id,coalesce(nullif(cl.razao_social,''),cl.nome),coalesce(cl.celular,''),coalesce(nullif(cl.telefone,''),cl.celular,''),
			coalesce(l.nome,''),cl.vendedor_id,coalesce(fu.nome,''),a.datas,a.ticket,a.compras,a.venda_id
		FROM agg a JOIN pessoas cl ON cl.id=a.cliente_id AND cl.papel='cliente' AND cl.deleted_at IS NULL AND cl.ativo
			LEFT JOIN lojas l ON l.id=a.loja_id LEFT JOIN funcionarios fu ON fu.id=cl.vendedor_id
		WHERE true`+vcond, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CarteiraItem{}
	for rows.Next() {
		var it CarteiraItem
		var datas []time.Time
		var ticket decimal.Decimal
		if err := rows.Scan(&it.ClienteID, &it.Cliente, &it.Celular, &it.Telefone, &it.Loja, &it.VendedorID, &it.Vendedor, &datas, &ticket, &it.Compras, &it.UltimaVendaID); err != nil {
			return nil, err
		}
		ciclo, ok := CicloMediano(datas)
		if !ok || len(datas) == 0 {
			continue
		}
		ultima := datas[0]
		it.UltimaCompra = ultima.Format("2006-01-02")
		it.Dias = int(hoje.Sub(ultima).Hours() / 24)
		if it.Nivel = NivelDeRisco(it.Dias, ciclo); it.Nivel == "" {
			continue
		}
		it.CicloDias = decimal.NewFromFloat(ciclo).Round(1).String()
		it.Razao = decimal.NewFromFloat(float64(it.Dias) / ciclo).Round(2).String()
		it.Ticket = ticket.Round(2).StringFixed(2)
		it.ValorEmRisco = ValorEmRisco(ticket, it.Dias, ciclo).StringFixed(2)
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ordenarCarteira(out, "valor_em_risco", true)
	return out, nil
}

// ordenarCarteira ordena pelo id da coluna; o desempate é sempre o nome e o id, para a paginação ser estável.
func ordenarCarteira(l []CarteiraItem, campo string, desc bool) {
	cmp := func(a, b CarteiraItem) int {
		switch campo {
		case "cliente":
			return br.CompararTexto(a.Cliente, b.Cliente)
		case "ultima_compra":
			return strings.Compare(a.UltimaCompra, b.UltimaCompra)
		case "dias":
			return a.Dias - b.Dias
		case "ciclo":
			return num.DecOuZero(a.CicloDias).Cmp(num.DecOuZero(b.CicloDias))
		case "ticket":
			return num.DecOuZero(a.Ticket).Cmp(num.DecOuZero(b.Ticket))
		case "nivel":
			return nivelPeso[a.Nivel] - nivelPeso[b.Nivel]
		case "loja":
			return br.CompararTexto(a.Loja, b.Loja)
		case "vendedor":
			return br.CompararTexto(a.Vendedor, b.Vendedor)
		}
		return num.DecOuZero(a.ValorEmRisco).Cmp(num.DecOuZero(b.ValorEmRisco))
	}
	sort.SliceStable(l, func(i, j int) bool {
		c := cmp(l[i], l[j])
		if c == 0 {
			c = br.CompararNome(l[i].Cliente, l[j].Cliente)
			if c == 0 {
				return l[i].ClienteID.String() < l[j].ClienteID.String()
			}
			return c < 0
		}
		if desc {
			return c > 0
		}
		return c < 0
	})
}

func resumoCarteira(l []CarteiraItem) CarteiraResumo {
	r := CarteiraResumo{}
	total := decimal.Zero
	for _, it := range l {
		switch it.Nivel {
		case NivelAtencao:
			r.Atencao++
		case NivelRisco:
			r.Risco++
		case NivelPerdido:
			r.Perdido++
		}
		total = total.Add(num.DecOuZero(it.ValorEmRisco))
	}
	r.ValorEmRisco = total.StringFixed(2)
	return r
}

func filtrarNivel(l []CarteiraItem, nivel string) []CarteiraItem {
	if nivel == "" {
		return l
	}
	out := make([]CarteiraItem, 0, len(l))
	for _, it := range l {
		if it.Nivel == nivel {
			out = append(out, it)
		}
	}
	return out
}

// CarteiraEmRisco é a lista «Parou de comprar»: clientes fora do ritmo, com o resumo por nível (o resumo ignora o filtro de nível).
func (s *Service) CarteiraEmRisco(ctx context.Context, fl FiltroCarteira) (CarteiraResultado, error) {
	for _, p := range PermsCarteira {
		if err := perms.Require(ctx, p); err != nil {
			return CarteiraResultado{}, err
		}
	}
	if !nivelValido(fl.Nivel) {
		return CarteiraResultado{}, apperr.Invalid(map[string]string{"nivel": "Use atencao, risco ou perdido."})
	}
	if fl.Page <= 0 {
		fl.Page = 1
	}
	if fl.PerPage <= 0 {
		fl.PerPage = 25
	}
	if fl.PerPage > porPaginaMax {
		return CarteiraResultado{}, apperr.Invalid(map[string]string{"per_page": "O máximo é 500 por página."})
	}
	for _, p := range []struct{ k, v string }{{"vendedor_id", fl.VendedorID}, {"cliente_id", fl.ClienteID}} { // ordem fixa: o erro é sempre o do primeiro campo errado (ROB-78)
		if p.v != "" {
			if _, err := idFiltro(p.k, p.v); err != nil {
				return CarteiraResultado{}, err
			}
		}
	}
	var todos []CarteiraItem
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, filtrar, err := lojasCarteira(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		todos, err = carteira(ctx, tx, map[string]string{"vendedor_id": fl.VendedorID, "cliente_id": fl.ClienteID}, lojas, filtrar)
		return err
	})
	if err != nil {
		return CarteiraResultado{}, err
	}
	out := CarteiraResultado{Resumo: resumoCarteira(todos), Page: fl.Page, PerPage: fl.PerPage}
	lista := filtrarNivel(todos, fl.Nivel)
	if fl.Sort != "" {
		ordenarCarteira(lista, fl.Sort, fl.Desc)
	}
	out.Total = len(lista)
	// PRINT-03: o mesmo limite de linhas na tela dos outros relatórios
	if out.ImpressaoControlada, err = s.conferirPagina(ctx, out.Total, fl.Page, fl.PerPage); err != nil {
		return CarteiraResultado{}, err
	}
	ini := min((fl.Page-1)*fl.PerPage, len(lista)) //janela:ok fatia em memória da lista já montada, não é SQL
	fim := min(ini+fl.PerPage, len(lista))
	out.Itens = lista[ini:fim]
	return out, nil
}

func lojasCarteira(ctx context.Context, tx pgx.Tx, loja string) ([]uuid.UUID, bool, error) {
	loja = strings.TrimSpace(loja)
	if loja != "" && loja != "todas" {
		// ROB-74: texto que não é id é 422 antes de ir ao banco (perms.ParseLojaFiltro); erro do banco volta como erro do banco
		id, err := perms.ParseLojaFiltro(loja)
		if err != nil {
			return nil, false, err
		}
		existe, err := db.ExistemTodos(ctx, tx, db.Lojas, []uuid.UUID{id})
		if err != nil {
			return nil, false, err
		}
		if !existe {
			return nil, false, apperr.Invalid(map[string]string{"loja_id": "Loja inexistente."})
		}
		loja = id.String()
	}
	if loja == "" {
		loja = "todas"
	}
	return perms.FiltroLojas(ctx, tx, loja)
}

// CarteiraDoCliente devolve o item de risco do cliente (selo «em risco» da ficha); Nivel vazio = no ritmo ou sem histórico.
func (s *Service) CarteiraDoCliente(ctx context.Context, cliente uuid.UUID) (CarteiraItem, error) {
	for _, p := range PermsCarteira {
		if err := perms.Require(ctx, p); err != nil {
			return CarteiraItem{}, err
		}
	}
	var l []CarteiraItem
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := acesso.ExigirCliente(ctx, tx, acesso.OpVer, cliente); err != nil {
			return err
		}
		var err error
		l, err = carteira(ctx, tx, map[string]string{"cliente_id": cliente.String()}, nil, false)
		return err
	})
	if err != nil || len(l) == 0 {
		return CarteiraItem{ClienteID: cliente}, err
	}
	return l[0], nil
}

// ---- relatório (Relatórios › Vendas, exportação, painel) ----

func carteiraEmRisco() *Def {
	return &Def{Perms: PermsCarteira, AceitaLoja: true, LojaPadrao: "todas", Run: rodarCarteira,
		Info: RelatorioInfo{ID: RelatorioCarteiraID, Grupo: GrupoVendas, Titulo: "Carteira em risco", Descricao: "Clientes que deixaram de comprar no ritmo habitual:  ciclo típico, dias sem comprar, nível de risco e valor em risco.",
			OrdemPadrao: "valor_em_risco", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{
				{"vendedor_id", "Vendedor", TipoPessoa, nil}, {"cliente_id", "Cliente", TipoPessoa, nil},
				{"situacao", "Nível de risco", TipoEscolha, []RelatorioOpcao{{NivelAtencao, "Atenção"}, {NivelRisco, "Risco"}, {NivelPerdido, "Perdido"}}},
			}),
			Colunas: colunasDe([]colunaDef{
				{"cliente", "Cliente", TipoTexto, "cliente", true, false},
				{"nivel", "Nível", TipoTexto, "nivel", true, false},
				{"ultima_compra", "Última compra", TipoData, "ultima_compra", true, false},
				{"dias", "Dias sem comprar", TipoNumero, "dias", true, false},
				{"ciclo", "Ciclo típico (dias)", TipoNumero, "ciclo", true, false},
				{"ticket", "Ticket médio", TipoDinheiro, "ticket", true, false},
				{"valor_em_risco", "Valor em risco", TipoDinheiro, "valor_em_risco", true, false},
				{"loja", "Loja", TipoTexto, "loja", true, false}, {"vendedor", "Vendedor", TipoTexto, "vendedor", true, false},
				{"compras", "Compras no ciclo", TipoNumero, "", false, false}, {"telefone", "Telefone", TipoTexto, "", false, false},
			}),
		},
	}
}

func rodarCarteira(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	if !nivelValido(c.F["situacao"]) {
		return out, apperr.Invalid(map[string]string{"situacao": "Valor inválido para este filtro."})
	}
	todos, err := carteira(ctx, tx, c.F, c.Lojas, c.LojasFiltrar)
	if err != nil {
		return out, err
	}
	r := resumoCarteira(todos)
	lista := filtrarNivel(todos, c.F["situacao"])
	out.Total = len(lista)
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Em atenção", Valor: strconv.Itoa(r.Atencao), Tipo: "numero"}, {Rotulo: "Em risco", Valor: strconv.Itoa(r.Risco), Tipo: "numero"}, {Rotulo: "Perdidos", Valor: strconv.Itoa(r.Perdido), Tipo: "numero"},
		{Rotulo: "Valor em risco", Valor: r.ValorEmRisco, Tipo: "dinheiro"},
	}
	if c.Limite <= 0 || (c.Exportar && len(lista) > c.Limite) {
		return out, nil
	}
	ordenarCarteira(lista, c.OrdemSQL, c.Desc)
	ini := min(c.Offset, len(lista))
	fim := min(ini+c.Limite, len(lista))
	for _, it := range lista[ini:fim] {
		out.Linhas = append(out.Linhas, map[string]string{
			"cliente": it.Cliente, "nivel": nivelRotulo[it.Nivel], "ultima_compra": it.UltimaCompra, "dias": strconv.Itoa(it.Dias), "ciclo": it.CicloDias,
			"ticket": it.Ticket, "valor_em_risco": it.ValorEmRisco, "loja": it.Loja, "vendedor": it.Vendedor, "compras": strconv.Itoa(it.Compras), "telefone": it.Telefone,
		})
	}
	return out, nil
}
