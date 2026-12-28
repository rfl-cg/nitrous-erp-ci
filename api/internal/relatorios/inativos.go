package relatorios

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/db"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/vendas"
)

const (
	RelatorioInativosID   = "clientes-inativos"
	InativosDiasPadrao    = 60
	InativosComprasPadrao = 2
	inativosMeses         = 12
)

var PermsInativos = []string{"relatorios.cadastros.ver", "cadastros.clientes.ver", "vendas.vendas.ver"}

type RelatorioInativoAcao struct {
	ClienteID string `json:"cliente_id"`
	Celular   string `json:"celular" sensivel:"contato"`
}

type RelatorioInativosResumo struct {
	Base       int    `json:"base"`
	Dias       int    `json:"dias"`
	Minimo     int    `json:"minimo"`
	Meses      int    `json:"meses"`
	Taxa       string `json:"taxa"`
	VariacaoPP string `json:"variacao_pp,omitempty"`
	Ticket     string `json:"ticket"`
	Perdido    string `json:"perdido"`
}

func clientesInativos() *Def {
	return &Def{Perms: PermsInativos, AceitaLoja: true, LojaPadrao: "todas", Run: rodarClientesInativos,
		Info: RelatorioInfo{ID: RelatorioInativosID, Grupo: GrupoCadastros, Titulo: "Clientes inativos", Descricao: "Clientes que deixaram de comprar, frequência anterior e receita estimada.",
			OrdemPadrao: "ultima_compra", AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{
				{"dias_inativo", "Sem comprar há", TipoTexto, nil}, {"vendedor_id", "Vendedor", TipoPessoa, nil},
				{"minimo_compras", "Mínimo de compras", TipoTexto, nil},
			}),
			Colunas: colunasDe([]colunaDef{
				{"cliente", "Cliente", TipoTexto, "lower(cliente)", true, false},
				{"ultima_compra", "Última compra", TipoData, "ultima_compra", true, false},
				{"ticket", "Ticket médio", TipoDinheiro, "ticket", true, false},
				{"intervalo", "Frequência anterior (dias)", TipoNumero, "intervalo", true, false},
				{"perdido", "Deixou de entrar", TipoDinheiro, "perdido", true, false},
				{"loja", "Loja", TipoTexto, "", true, false}, {"vendedor", "Vendedor", TipoTexto, "", true, false},
				{"dias", "Dias sem comprar", TipoNumero, "", true, false}, {"compras", "Compras", TipoNumero, "", true, false},
				{"telefone", "Telefone", TipoTexto, "", false, false}, {"cidade", "Cidade", TipoTexto, "", false, false},
			}),
		},
	}
}

func rodarClientesInativos(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	dias, err := inteiroInativos(c.F, "dias_inativo", InativosDiasPadrao, 1, 3650)
	if err != nil {
		return out, err
	}
	minimo, err := inteiroInativos(c.F, "minimo_compras", InativosComprasPadrao, 1, 10000)
	if err != nil {
		return out, err
	}
	b := db.NovasCondicoes().ComArgs(br.Hoje(), dias, minimo, inativosMeses)
	b.Raw("p.deleted_at IS NULL AND " + vendas.CondicaoEtapaVendaSQL + " AND s.lanca_financeiro AND cl.deleted_at IS NULL AND p.data_venda <= $1::date")
	if c.LojasFiltrar {
		b.Add("p.loja_id = ANY(?::uuid[])", c.Lojas)
	}
	if err := aplicarEscopo(ctx, tx, b, acesso.DomVendas, "p"); err != nil { // PERM-05: o relatório herda o escopo das vendas
		return out, err
	}
	if v := c.F["vendedor_id"]; v != "" {
		if err := confereTexto(ctx, tx, v, "vendedor_id"); err != nil {
			return out, err
		}
		b.Add("p.vendedor_id = ?", v)
	}

	// Duas coortes com a mesma regra: compradores ativos no começo do período.
	// A janela mais antiga começa 12 meses antes do início do período anterior.
	base := `WITH vendas AS MATERIALIZED (
		SELECT p.id,p.cliente_id,p.data_venda,p.total,p.loja_id,p.vendedor_id
		FROM pedidos p JOIN pessoas cl ON cl.id=p.cliente_id JOIN situacoes_pedido s ON s.id=p.situacao_venda_id
		WHERE ` + strings.Join(b.Onde, " AND ") + `
		  AND p.data_venda >= ($1::date - 2*$2::int - make_interval(months => $4::int))::date
	), cortes AS (
		SELECT n,$1::date-(n+1)*$2::int inicio,$1::date-n*$2::int fim FROM generate_series(0,1) n
	), historico AS (
		SELECT n,inicio,fim,cliente_id,
			max(data_venda) FILTER (WHERE no_inicio) ultima_compra,
			max(data_venda) ultima_no_fim,
			(array_agg(loja_id ORDER BY data_venda DESC,id DESC) FILTER (WHERE no_inicio))[1] loja_id,
			(array_agg(vendedor_id ORDER BY data_venda DESC,id DESC) FILTER (WHERE no_inicio))[1] vendedor_id,
			count(*) FILTER (WHERE no_inicio)::int compras,avg(total) FILTER (WHERE no_inicio) ticket,
			(max(data_venda) FILTER (WHERE no_inicio)-min(data_venda) FILTER (WHERE no_inicio))::numeric amplitude
		FROM (
			SELECT c.*,v.*,v.data_venda<=c.inicio no_inicio
			FROM cortes c JOIN vendas v ON v.data_venda BETWEEN (c.inicio-make_interval(months => $4::int))::date AND c.fim
		) compras
		GROUP BY n,inicio,fim,cliente_id
	), elegiveis AS MATERIALIZED (
		SELECT h.*,CASE WHEN compras>1 THEN greatest(1,amplitude/(compras-1)) END intervalo
		FROM historico h WHERE h.compras >= $3::int AND h.inicio-h.ultima_compra < $2::int
	), inativos AS MATERIALIZED (
		SELECT h.*,h.fim-h.ultima_compra dias,
			h.ultima_compra >= (h.fim-make_interval(months => $4::int))::date recente,
			coalesce(round((h.fim-h.ultima_compra)*h.ticket/h.intervalo,2),0) perdido
		FROM elegiveis h WHERE h.ultima_no_fim = h.ultima_compra
	), resumo AS (
		SELECT (SELECT count(*) FROM elegiveis WHERE n=0) base,
			(SELECT count(*) FROM elegiveis WHERE n=1) base_anterior,
			count(*) FILTER (WHERE n=0 AND recente) total,
			count(*) FILTER (WHERE n=0) atual,count(*) FILTER (WHERE n=1) anterior,
			coalesce(sum(perdido) FILTER (WHERE n=0 AND recente),0) perdido,
			coalesce(avg(ticket) FILTER (WHERE n=0 AND recente),0) ticket
		FROM inativos
	) `
	linhas := "'[]'::jsonb"
	if c.Limite > 0 {
		ordem := c.OrdemSQL + " " + c.Direcao() + " NULLS LAST,cliente_id"
		limite := strconv.Itoa(c.Limite)
		if c.Exportar {
			limite = "(SELECT CASE WHEN total <= " + limite + " THEN " + limite + " ELSE 0 END FROM resumo)"
		}
		linhas = fmt.Sprintf(`(SELECT coalesce(jsonb_agg(to_jsonb(r) ORDER BY %s),'[]'::jsonb) FROM (
			SELECT * FROM (
				SELECT i.cliente_id,coalesce(nullif(p.razao_social,''),p.nome) cliente,i.ultima_compra,i.dias,
					round(i.ticket,2) ticket,round(i.intervalo,1) intervalo,i.compras,i.perdido,l.nome loja,
					coalesce(f.nome,'') vendedor,coalesce(p.celular,'') celular,
					coalesce(nullif(p.telefone,''),p.celular,'') telefone,coalesce(e.cidade,'') cidade
				FROM inativos i JOIN pessoas p ON p.id=i.cliente_id JOIN lojas l ON l.id=i.loja_id
				LEFT JOIN funcionarios f ON f.id=i.vendedor_id
				%s
				WHERE i.n=0 AND i.recente
			) dados ORDER BY %s LIMIT %s OFFSET %d -- janela:ok motor de relatórios: limite pode ser subconsulta de exportação
		) r)`, ordem, endereco.Lateral("e", "p.id", endereco.Cidade), ordem, limite, c.Offset)
	}
	resumo := &RelatorioInativosResumo{Dias: dias, Minimo: minimo, Meses: inativosMeses}
	var baseAnterior, inativosAtuais, inativosAnteriores int
	var perdido, ticket decimal.Decimal
	var raw []byte
	// x:ok sql: linhas é literal ou jsonb_agg com a ordem do Def (R); valores em $n
	err = tx.QueryRow(ctx, base+"SELECT base,base_anterior,total,atual,anterior,perdido,ticket,"+linhas+" FROM resumo", b.Args...).
		Scan(&resumo.Base, &baseAnterior, &out.Total, &inativosAtuais, &inativosAnteriores, &perdido, &ticket, &raw)
	if err != nil {
		return out, err
	}
	taxa := taxaInativos(inativosAtuais, resumo.Base)
	resumo.Taxa, resumo.Ticket, resumo.Perdido = taxa.StringFixed(2), ticket.StringFixed(2), perdido.StringFixed(2)
	if baseAnterior > 0 {
		resumo.VariacaoPP = taxa.Sub(taxaInativos(inativosAnteriores, baseAnterior)).StringFixed(2)
	}
	out.Inativos = resumo
	var pagina []map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&pagina); err != nil {
		return out, err
	}
	for _, linha := range pagina {
		out.Linhas = append(out.Linhas, linhaJSON(linha))
	}
	return out, err
}

func inteiroInativos(f map[string]string, campo string, padrao, min, max int) (int, error) {
	if f[campo] == "" {
		return padrao, nil
	}
	n, err := strconv.Atoi(f[campo])
	if err != nil || n < min || n > max {
		return 0, apperr.Invalid(map[string]string{campo: fmt.Sprintf("Informe um inteiro de %d a %d.", min, max)})
	}
	return n, nil
}

func taxaInativos(n, base int) decimal.Decimal {
	if base == 0 {
		return decimal.Zero
	}
	return decimal.NewFromInt(int64(n)).Mul(decimal.NewFromInt(100)).Div(decimal.NewFromInt(int64(base)))
}

// CondicaoPublicoInativoSQL aplica, por cliente, a coorte atual do N-03.
// filtroVendas, dias e hoje são fragmentos internos montados pelo repositório.
func CondicaoPublicoInativoSQL(filtroVendas, dias, hoje string) string {
	return fmt.Sprintf(`(SELECT count(*) FILTER (WHERE p.data_venda <= %[5]s-%[1]s::int) >= %[2]d
		AND max(p.data_venda) <= %[5]s-%[1]s::int
		AND max(p.data_venda) > %[5]s-2*%[1]s::int
		AND max(p.data_venda) >= (%[5]s-make_interval(months=>%[4]d))::date
		FROM pedidos p JOIN situacoes_pedido s ON s.id=p.situacao_venda_id AND s.lanca_financeiro
		WHERE %[3]s AND p.data_venda >= (%[5]s-%[1]s::int-make_interval(months=>%[4]d))::date)`,
		dias, InativosComprasPadrao, filtroVendas, inativosMeses, hoje)
}
