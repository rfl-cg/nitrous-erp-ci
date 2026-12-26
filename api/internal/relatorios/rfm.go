package relatorios

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// LX-03: RFM por cliente (recência, frequência, valor) e «Quem deve comprar» (próxima compra esperada pelo ciclo).
//
// As duas leituras partem das vendas por cliente dos relatórios de clientes (sqlVendasLeve + filtrosVendaCliente: venda
// concretizada, não excluída, lojas do usuário), as mesmas da Curva ABC de clientes. O ciclo vem de CicloMediano (carteira_risco.go, sobre platform/ciclo): uma conta só
// para a carteira em risco, o «Quem deve comprar» e o CRM de campo.

const (
	RelatorioRFMID         = "clientes-rfm"
	RelatorioQuemCompraID  = "quem-deve-comprar"
	rfmJanelaDias          = 365 // período padrão do RFM
	quemCompraAntecedencia = 7   // dias antes da data esperada em que o cliente já entra na lista
)

var PermsRFM = []string{"relatorios.vendas.ver", "vendas.vendas.ver"}

// Segmentos do RFM: a nota R (1–5, 5 = comprou há pouco) e a média arredondada de F e M (1–5) definem o segmento.
var segmentosRFM = []RelatorioOpcao{
	{"campeoes", "Campeões"}, {"fieis", "Fiéis"}, {"promissores", "Promissores"}, {"em_risco", "Em risco"}, {"hibernando", "Hibernando"}, {"perdidos", "Perdidos"},
}

func rotuloSegmento(id string) string {
	for _, o := range segmentosRFM {
		if o.Valor == id {
			return o.Rotulo
		}
	}
	return id
}

// sqlVendasLeve é a leitura enxuta das vendas por cliente (cliente, valor e data), sem os custos e devoluções de
// sqlVendasCliente: o RFM e o «Quem deve comprar» só precisam de quando e quanto.
func sqlVendasLeve(where []string) string {
	return `SELECT p.cliente_id chave,coalesce(nullif(cl.razao_social,''),cl.nome) nome,coalesce(cl.documento,'') documento,p.total valor,p.data_venda data
 FROM pedidos p JOIN situacoes_pedido s ON s.id=p.situacao_venda_id JOIN pessoas cl ON cl.id=p.cliente_id WHERE ` + strings.Join(where, " AND ")
}

// sqlRFM monta o WITH até a CTE z: uma linha por cliente com recência, frequência (dias com compra), valor, as notas 1–5 e o
// segmento (seg). A nota é por quintil do ranking (rank com empate: quem empata tem a mesma nota), em inteiros, sem arredondar.
// Com menos de 5 valores diferentes numa dimensão não há quintil: todos ficam com nota 3 nela (um comprador só, hoje, não é «Perdido»).
// Segmento (decisão do orquestrador no lugar do Rafael, 02/12/2026), com FM = média de F e M arredondada para cima:
// Campeões R≥4 e FM≥4; Fiéis R≥3 e FM≥3; Promissores R≥3 e FM≤2; Em risco R≤2 e FM≥3; Hibernando R=2 e FM≤2; Perdidos R=1 e FM≤2.
func sqlRFM(ctx context.Context, tx pgx.Tx, c Consulta) (string, *db.Condicoes, error) {
	cc := semFiltros(c, "situacao")
	hoje := br.HojeEm(time.UTC)
	if cc.F["de"] == "" && cc.F["ate"] == "" {
		cc.F["de"], cc.F["ate"] = hoje.AddDate(0, 0, -rfmJanelaDias).Format("2006-01-02"), hoje.Format("2006-01-02")
	}
	b, err := filtrosVendaCliente(ctx, tx, cc)
	if err != nil {
		return "", nil, err
	}
	pHoje := b.Param(hoje.Format("2006-01-02"))
	nota := func(col, dist string) string {
		return fmt.Sprintf("CASE WHEN d.%s<5 THEN 3 ELSE 1+coalesce(least(4,(rank() OVER (ORDER BY %s)-1)*5/nullif(count(*) OVER ()-1,0)),0)::int END", dist, col)
	}
	q := `WITH l AS (` + sqlVendasLeve(b.Onde) + `), r AS (SELECT chave,max(nome) cliente,max(documento) documento,count(DISTINCT data)::int freq,sum(valor) valor,max(data) ultima FROM l GROUP BY chave),
 d AS (SELECT count(DISTINCT ultima) du,count(DISTINCT freq) df,count(DISTINCT valor) dv FROM r),
 s AS (SELECT r.*,` + pHoje + `::date-ultima rec,` + nota("ultima", "du") + ` nr,` + nota("freq", "df") + ` nf,` + nota("valor", "dv") + ` nm FROM r,d),
 z AS (SELECT s.*,CASE WHEN nr>=4 AND (nf+nm+1)/2>=4 THEN 'campeoes' WHEN nr>=3 AND (nf+nm+1)/2>=3 THEN 'fieis' WHEN nr>=3 THEN 'promissores'
 WHEN (nf+nm+1)/2>=3 THEN 'em_risco' WHEN nr=2 THEN 'hibernando' ELSE 'perdidos' END seg FROM s) `
	return q, b, nil
}

func clientesRFM() *Def {
	return &Def{Perms: PermsRFM, AceitaLoja: true, LojaPadrao: "todas", Run: rodarRFM,
		Info: RelatorioInfo{ID: RelatorioRFMID, Grupo: GrupoVendas, Titulo: "Clientes por RFM", Descricao: "Nota de 1 a 5 em recência, frequência e valor de cada cliente, e o segmento: Campeões, Fiéis, Promissores, Em risco, Hibernando ou Perdidos. Padrão: últimos 12 meses.",
			OrdemPadrao: "valor_total", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{
				{"de", "Período inicial", TipoData, nil}, {"ate", "Período final", TipoData, nil},
				{"vendedor_id", "Vendedor", TipoPessoa, nil}, {"situacao", "Segmento", TipoEscolha, segmentosRFM},
			}),
			Colunas: colunasDe([]colunaDef{
				{"cliente", "Cliente", TipoTexto, "lower(cliente)", true, false}, {"segmento", "Segmento", TipoSelo, "seg", true, false},
				{"rfm", "RFM", TipoTexto, "(nr*100+nf*10+nm)", true, false},
				{"ultima_compra", "Última compra", TipoData, "ultima", true, false}, {"recencia", "Dias sem comprar", TipoNumero, "rec", true, false},
				{"frequencia", "Compras", TipoNumero, "freq", true, false}, {"valor_total", "Valor total", TipoDinheiro, "valor", true, false},
				{"nota_r", "R", TipoNumero, "nr", false, false}, {"nota_f", "F", TipoNumero, "nf", false, false}, {"nota_m", "M", TipoNumero, "nm", false, false},
				{"documento", "CPF/CNPJ", TipoTexto, "documento", false, false},
			})}}
}

func rodarRFM(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	if seg := c.F["situacao"]; seg != "" && rotuloSegmento(seg) == seg {
		return out, apperr.Invalid(map[string]string{"situacao": "Valor inválido para este filtro."})
	}
	base, b, err := sqlRFM(ctx, tx, c)
	if err != nil {
		return out, err
	}
	argsContagem := slices.Clone(b.Args) // a contagem por segmento não leva o filtro de segmento
	pSeg := b.Param(c.F["situacao"])
	filtro := "(" + pSeg + "::text='' OR seg=" + pSeg + "::text)"
	// Uma consulta só: contagem por segmento (cartões, sempre do conjunto todo) e, somando o segmento escolhido, o total.
	rows, err := tx.Query(ctx, base+"SELECT seg,count(*)::int FROM z GROUP BY seg", argsContagem...)
	if err != nil {
		return out, err
	}
	por := map[string]int{}
	for rows.Next() {
		var sg string
		var n int
		if err := rows.Scan(&sg, &n); err != nil {
			rows.Close()
			return out, err
		}
		por[sg] = n
		if c.F["situacao"] == "" || c.F["situacao"] == sg {
			out.Total += n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	for _, o := range segmentosRFM {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: o.Rotulo, Valor: strconv.Itoa(por[o.Valor]), Tipo: "numero"})
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	sql := base + fmt.Sprintf(`SELECT to_jsonb(r) FROM (SELECT cliente,documento,ultima ultima_compra,rec recencia,freq frequencia,round(valor,2) valor_total,nr nota_r,nf nota_f,nm nota_m,
 nr::text||nf::text||nm::text rfm,seg segmento,row_number() OVER (ORDER BY %s %s NULLS LAST,valor DESC,freq DESC,lower(cliente),chave) rn
 FROM z WHERE %s ORDER BY rn LIMIT %d OFFSET %d) r ORDER BY rn`, c.OrdemSQL, c.Direcao(), filtro, c.Limite, c.Offset) //janela:ok motor de relatórios: Limite e Offset já vêm conferidos do service
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC, janela por inteiros e filtro com $n
	if out.Linhas, err = jsonLinhas(ctx, tx, sql, b.Args); err != nil {
		return out, err
	}
	for _, l := range out.Linhas {
		l["documento"] = br.FormatDoc(l["documento"])
		l["segmento"] = rotuloSegmento(l["segmento"])
	}
	return out, nil
}

// ---- RFM de um cliente (selo da ficha) ----

type RFMCliente struct {
	ClienteID    uuid.UUID `json:"cliente_id"`
	Segmento     string    `json:"segmento" enum:"campeoes,fieis,promissores,em_risco,hibernando,perdidos," doc:"Vazio = sem compras nos últimos 12 meses"`
	SegmentoNome string    `json:"segmento_nome"`
	R            int       `json:"r" doc:"Nota de recência, 1 a 5"`
	F            int       `json:"f" doc:"Nota de frequência, 1 a 5"`
	M            int       `json:"m" doc:"Nota de valor, 1 a 5"`
	Compras      int       `json:"compras"`
	Dias         int       `json:"dias" doc:"Dias desde a última compra"`
	Valor        string    `json:"valor"`
}

// rfmCache guarda, por conjunto de lojas e dia, as notas de todos os clientes por 5 minutos: a ficha de cada cliente não refaz
// a conta das notas sobre a base inteira (os cortes dos quintis dependem de todos). A ficha pode atrasar até 5 minutos.
var rfmCache = struct {
	sync.Mutex
	m map[string]rfmEntrada
}{m: map[string]rfmEntrada{}}

type rfmEntrada struct {
	em  time.Time
	por map[uuid.UUID]RFMCliente
}

const rfmCacheTTL = 5 * time.Minute

func rfmDeTodos(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]RFMCliente, error) {
	lojas, filtrar, err := perms.FiltroLojas(ctx, tx, "todas")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(lojas))
	for i, l := range lojas {
		ids[i] = l.String()
	}
	sort.Strings(ids)
	// A empresa entra na chave: quem vê todas as lojas (filtrar=false) tem a mesma lista vazia em qualquer empresa.
	chave := fmt.Sprint(authctx.Atual(ctx).TenantID, "|", filtrar, "|", strings.Join(ids, ","), "|", br.Hoje())
	// PERM-05: com escopo de vendas a conta é da pessoa, então ela não lê nem grava o cache (que é de quem não tem corte).
	escopo, err := acesso.Escopo(ctx, tx, acesso.DomVendas, acesso.OpVer)
	if err != nil {
		return nil, err
	}
	usaCache := !escopo.Restrito()
	rfmCache.Lock()
	if e, ok := rfmCache.m[chave]; ok && usaCache && time.Since(e.em) < rfmCacheTTL {
		rfmCache.Unlock()
		return e.por, nil
	}
	rfmCache.Unlock()
	base, b, err := sqlRFM(ctx, tx, Consulta{F: map[string]string{}, Lojas: lojas, LojasFiltrar: filtrar})
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, base+"SELECT chave,seg,nr,nf,nm,freq,rec,valor FROM z", b.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	por := map[uuid.UUID]RFMCliente{}
	for rows.Next() {
		var r RFMCliente
		var valor decimal.Decimal
		if err := rows.Scan(&r.ClienteID, &r.Segmento, &r.R, &r.F, &r.M, &r.Compras, &r.Dias, &valor); err != nil {
			return nil, err
		}
		r.Valor, r.SegmentoNome = valor.StringFixed(2), rotuloSegmento(r.Segmento)
		por[r.ClienteID] = r
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !usaCache {
		return por, nil
	}
	rfmCache.Lock()
	if len(rfmCache.m) > 64 {
		rfmCache.m = map[string]rfmEntrada{}
	}
	rfmCache.m[chave] = rfmEntrada{time.Now(), por}
	rfmCache.Unlock()
	return por, nil
}

// RFMDoCliente devolve as notas e o segmento do cliente, calculados sobre todos os clientes das lojas do usuário (últimos 12 meses).
func (s *Service) RFMDoCliente(ctx context.Context, cliente uuid.UUID) (RFMCliente, error) {
	out := RFMCliente{ClienteID: cliente}
	for _, p := range PermsRFM {
		if err := perms.Require(ctx, p); err != nil {
			return out, err
		}
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		por, err := rfmDeTodos(ctx, tx)
		if err != nil {
			return err
		}
		// depois da conta: o escopo de clientes arma a rede do banco (rede_rls), que cortaria o JOIN e envenenaria o cache
		if err := acesso.ExigirCliente(ctx, tx, acesso.OpVer, cliente); err != nil {
			return err
		}
		if r, ok := por[cliente]; ok {
			out = r
		}
		return nil
	})
	return out, err
}

// ---- Quem deve comprar ----

type quemCompra struct {
	cliente, telefone, vendedor, ultima, proxima, situacao string
	ciclo                                                  float64
	atraso, compras                                        int
	ticket                                                 decimal.Decimal
	id                                                     string
}

func quemDeveComprar() *Def {
	return &Def{Perms: PermsRFM, AceitaLoja: true, LojaPadrao: "todas", Run: rodarQuemDeveComprar,
		Info: RelatorioInfo{ID: RelatorioQuemCompraID, Grupo: GrupoVendas, Titulo: "Quem deve comprar", Descricao: "Clientes cuja próxima compra esperada, pelo ritmo de compra de cada um, já passou ou chega em até 7 dias.",
			OrdemPadrao: "proxima_compra", AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{
				{"vendedor_id", "Vendedor", TipoPessoa, nil}, {"cliente_id", "Cliente", TipoPessoa, nil},
				{"situacao", "Situação", TipoEscolha, []RelatorioOpcao{{"atrasado", "Já passou da data"}, {"proximo", "Chega em até 7 dias"}}},
			}),
			Colunas: colunasDe([]colunaDef{
				{"cliente", "Cliente", TipoTexto, "cliente", true, false}, {"situacao", "Situação", TipoSelo, "situacao", true, false},
				{"ultima_compra", "Última compra", TipoData, "ultima_compra", true, false}, {"ciclo", "Ciclo típico (dias)", TipoNumero, "ciclo", true, false},
				{"proxima_compra", "Próxima compra esperada", TipoData, "proxima_compra", true, false}, {"atraso", "Dias de atraso", TipoNumero, "atraso", true, false},
				{"ticket", "Ticket médio", TipoDinheiro, "ticket", true, false}, {"vendedor", "Vendedor", TipoTexto, "vendedor", true, false},
				{"compras", "Compras no ciclo", TipoNumero, "", false, false}, {"telefone", "Telefone", TipoTexto, "", false, false},
			})}}
}

func rodarQuemDeveComprar(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	filtroSit := c.F["situacao"]
	hojeS := br.Hoje()
	hoje, _ := br.DataISO(hojeS)
	vendedor := c.F["vendedor_id"]
	if vendedor != "" {
		if err := confere(ctx, tx, uuid.MustParse(vendedor), "vendedor_id"); err != nil {
			return out, err
		}
	}
	// O ritmo olha as vendas de dois anos de todas as lojas do usuário; o vendedor é o da carteira (cadastro do cliente).
	cc := semFiltros(c, "vendedor_id", "situacao")
	cc.F["de"], cc.F["ate"] = hoje.AddDate(0, 0, -CarteiraJanelaDias).Format("2006-01-02"), hojeS
	b, err := filtrosVendaCliente(ctx, tx, cc)
	if err != nil {
		return out, err
	}
	np, nv := b.Param(CarteiraPedidos), b.Param(vendedor)
	// x:ok sql: sqlVendasLeve monta o WHERE com $n dos filtros; np e nv são os $n de CarteiraPedidos e do vendedor
	rows, err := tx.Query(ctx, fmt.Sprintf(`WITH l AS (%s), rn AS (SELECT chave,nome,data,valor,row_number() OVER (PARTITION BY chave ORDER BY data DESC) n FROM l),
 agg AS (SELECT chave,max(nome) nome,array_agg(data ORDER BY data DESC) datas,avg(valor) ticket,count(DISTINCT data)::int compras FROM rn WHERE n<=%s::int GROUP BY chave)
 SELECT a.chave,a.nome,a.datas,a.ticket,a.compras,coalesce(nullif(cl.telefone,''),cl.celular,''),coalesce(fu.nome,'')
 FROM agg a JOIN pessoas cl ON cl.id=a.chave AND cl.deleted_at IS NULL AND cl.ativo LEFT JOIN funcionarios fu ON fu.id=cl.vendedor_id
 WHERE (%s::text='' OR cl.vendedor_id::text=%s::text)`, sqlVendasLeve(b.Onde), np, nv, nv), b.Args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var lista []quemCompra
	var atrasados, proximos int
	esperado := decimal.Zero
	for rows.Next() {
		var q quemCompra
		var id uuid.UUID
		var datas []time.Time
		if err := rows.Scan(&id, &q.cliente, &datas, &q.ticket, &q.compras, &q.telefone, &q.vendedor); err != nil {
			return out, err
		}
		cic, ok := CicloMediano(datas) // a mesma conta da carteira em risco (LX-04): mediana, mínimo de três compras em dias diferentes
		if !ok {
			continue
		}
		q.ciclo = cic
		ultima := datas[0]
		prox := ultima.AddDate(0, 0, int(q.ciclo+0.5))
		q.atraso = int(hoje.Sub(prox).Hours() / 24)
		switch {
		case q.atraso > 0:
			q.situacao = "Atrasado"
		case q.atraso >= -quemCompraAntecedencia:
			q.situacao = "Chega em breve"
		default:
			continue
		}
		if (filtroSit == "atrasado" && q.atraso <= 0) || (filtroSit == "proximo" && q.atraso > 0) {
			continue
		}
		q.id, q.ultima, q.proxima = id.String(), ultima.Format("2006-01-02"), prox.Format("2006-01-02")
		if q.atraso > 0 {
			atrasados++
		} else {
			proximos++
		}
		esperado = esperado.Add(q.ticket)
		lista = append(lista, q)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.Total = len(lista)
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Já passaram da data", Valor: strconv.Itoa(atrasados), Tipo: "numero"}, {Rotulo: "Chegam em até 7 dias", Valor: strconv.Itoa(proximos), Tipo: "numero"},
		{Rotulo: "Valor esperado", Valor: esperado.Round(2).StringFixed(2), Tipo: "dinheiro", Detalhe: "soma dos tickets médios"},
	}
	if c.Limite <= 0 || (c.Exportar && len(lista) > c.Limite) {
		return out, nil
	}
	sort.SliceStable(lista, func(i, j int) bool {
		a, z := lista[i], lista[j]
		cmp := 0
		switch c.OrdemSQL {
		case "cliente":
			cmp = strings.Compare(strings.ToLower(a.cliente), strings.ToLower(z.cliente))
		case "situacao":
			cmp = a.atraso - z.atraso
		case "ultima_compra":
			cmp = strings.Compare(a.ultima, z.ultima)
		case "ciclo":
			cmp = int((a.ciclo - z.ciclo) * 10)
		case "atraso":
			cmp = a.atraso - z.atraso
		case "ticket":
			cmp = a.ticket.Cmp(z.ticket)
		case "vendedor":
			cmp = strings.Compare(strings.ToLower(a.vendedor), strings.ToLower(z.vendedor))
		default:
			cmp = strings.Compare(a.proxima, z.proxima)
		}
		if cmp == 0 {
			if cmp = strings.Compare(strings.ToLower(a.cliente), strings.ToLower(z.cliente)); cmp == 0 {
				return a.id < z.id
			}
			return cmp < 0
		}
		if c.Desc {
			return cmp > 0
		}
		return cmp < 0
	})
	ini := min(c.Offset, len(lista))
	fim := min(ini+c.Limite, len(lista))
	for _, q := range lista[ini:fim] {
		out.Linhas = append(out.Linhas, map[string]string{
			"cliente": q.cliente, "situacao": q.situacao, "ultima_compra": q.ultima, "ciclo": decimal.NewFromFloat(q.ciclo).Round(1).String(),
			"proxima_compra": q.proxima, "atraso": strconv.Itoa(max(q.atraso, 0)), "ticket": q.ticket.Round(2).StringFixed(2), "vendedor": q.vendedor, "compras": strconv.Itoa(q.compras), "telefone": q.telefone,
		})
	}
	return out, nil
}
