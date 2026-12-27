package relatorios

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"nitrous/api/internal/platform/db"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/custosql"
	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// LX-14d: compras × custo vendido. Dois relatórios sobre o mesmo cálculo (custosComprasSQL):
//   - «Custo que subiu»: a última compra do produto na loja saiu mais cara que o custo cadastrado (acima de X%), com o efeito na
//     margem dos orçamentos abertos e das tabelas de preço;
//   - «Custo defasado»: o custo não muda há N dias embora tenha havido compra depois, ou o produto não tem custo («Sem custo»).
//
// O custo da última compra é o custo unitário do movimento de entrada (já em unidade de estoque: fator da embalagem e rateio de
// frete e impostos da OE-02), sem as compras estornadas depois. Mudar o custo é a reavaliação da OE-21 (estoque.ReavaliarCusto),
// nunca um UPDATE daqui. Tudo é custo: o relatório exige relatorios.custos.ver.
const (
	RelatorioCustoSubiuID    = "custo-que-subiu"
	RelatorioCustoDefasadoID = "custo-defasado"
	CustoAltaPadrao          = custosql.AltaPadraoPct
	CustoDiasDefasadoPadrao  = 90
	seloSubiu, seloSemCusto  = "Subiu", "Sem custo"
	seloDefasado             = "Defasado"
)

var permsCustosCompras = []string{"relatorios.estoque.ver", PermCustos}

// RelatorioCustoAcao é o que a tela precisa para «Atualizar custo» de cada linha: o produto, a loja e o custo da última compra.
type RelatorioCustoAcao struct {
	ItemID        string `json:"item_id"`
	LojaID        string `json:"loja_id"`
	Produto       string `json:"produto"`
	Loja          string `json:"loja"`
	CustoAtual    string `json:"custo_atual" doc:"Custo registrado na loja, 4 casas" sensivel:"custo"`
	CustoSugerido string `json:"custo_sugerido" doc:"Custo unitário da última compra (unidade de estoque), 4 casas; vazio sem compra" sensivel:"custo"`
	PodeAtualizar bool   `json:"pode_atualizar" doc:"Há custo de compra para sugerir"`
}

func custoQueSubiu() *Def {
	return &Def{Perms: permsCustosCompras, AceitaLoja: true, LojaPadrao: "todas", Run: rodarCustosCompras(true), ColunaProduto: "produto", ChaveProduto: "item_id",
		Info: RelatorioInfo{ID: RelatorioCustoSubiuID, Grupo: GrupoEstoque, Titulo: "Custo que subiu",
			Descricao:   "Produtos cuja última compra saiu mais cara que o custo registrado na loja (o custo médio, quando a regra de custo das compras é «médio»), com o efeito na margem dos orçamentos abertos e das tabelas de preço. Produto com custo registrado zero não entra aqui: aparece em «Custo defasado» como «Sem custo».",
			OrdemPadrao: "alta_pct", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{{"alta_minima", "Alta mínima (%)", TipoTexto, nil}, {"item_id", "Produto", TipoTexto, nil}, {"grupo_id", "Grupo", TipoTexto, nil}}),
			Colunas: colunasCustosCompras(),
		}}
}

func custoDefasado() *Def {
	return &Def{Perms: permsCustosCompras, AceitaLoja: true, LojaPadrao: "todas", Run: rodarCustosCompras(false), ColunaProduto: "produto", ChaveProduto: "item_id",
		Info: RelatorioInfo{ID: RelatorioCustoDefasadoID, Grupo: GrupoEstoque, Titulo: "Custo defasado",
			Descricao:   "Produtos sem custo ou com o custo parado há dias apesar de compras depois da última atualização.",
			OrdemPadrao: "dias", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{{"dias_defasado", "Sem atualizar há (dias)", TipoTexto, nil}, {"item_id", "Produto", TipoTexto, nil}, {"grupo_id", "Grupo", TipoTexto, nil}}),
			Colunas: colunasCustosCompras(),
		}}
}

func colunasCustosCompras() []RelatorioColuna {
	return colunasDe([]colunaDef{
		{"codigo", "Código", TipoTexto, "codigo", true, false}, {"produto", "Produto", TipoTexto, "lower(produto)", true, false},
		{"loja", "Loja", TipoTexto, "loja", true, false}, {"situacao", "Situação", TipoSelo, "situacao", true, false},
		{"custo_registrado", "Custo registrado", TipoDinheiro, "custo_registrado", true, true},
		{"custo_compra", "Custo da última compra", TipoDinheiro, "custo_compra", true, true},
		{"alta_pct", "Alta (%)", TipoNumero, "alta_pct", true, true},
		{"ultima_compra", "Última compra", TipoData, "ultima_compra", true, true}, {"compra", "Compra", TipoNumero, "compra", false, true},
		{"dias", "Dias sem atualizar", TipoNumero, "dias", true, true},
		{"orcamentos", "Orçamentos abertos", TipoNumero, "orcamentos", true, true},
		{"impacto_orcamentos", "Custo a mais nos orçamentos", TipoDinheiro, "impacto_orcamentos", true, true},
		{"margem_orcamentos", "Margem dos orçamentos (%)", TipoNumero, "margem_orcamentos", false, true},
		{"margem_orcamentos_nova", "Margem com o custo novo (%)", TipoNumero, "margem_orcamentos_nova", false, true},
		{"tabelas_abaixo", "Tabelas abaixo do custo novo", TipoNumero, "tabelas_abaixo", false, true},
		{"margem_tabela_nova", "Pior margem de tabela (%)", TipoNumero, "margem_tabela_nova", false, true},
	})
}

// custosComprasSQL devolve o WITH que calcula uma linha por produto e loja (só produtos com saldo ou compra), com
// $1 = hoje, $2 = alta mínima em % e $3 = dias de defasagem.
func custosComprasSQL(where, situacao, filtro string) string {
	return `WITH base AS (
 SELECT x.item_id,x.loja_id,i.codigo,i.nome produto,l.nome loja,x.atual,coalesce(x.custo_medio,` + movimento.CustoCadastroSQL + `) reg,
  greatest(i.created_at,(SELECT max(h.created_at) FROM custo_historico h WHERE h.item_id=x.item_id AND h.loja_id=x.loja_id),
   CASE WHEN x.custo_medio IS NULL THEN (SELECT max(a.created_at) FROM audit_log a WHERE a.entidade='produto' AND a.entidade_id=x.item_id AND a.acao='atualizado'
    AND a.dados->'mudancas' ?| ARRAY['custo','despesas_acessorias','outras_despesas']) END) atualizado
 FROM item_lojas x JOIN itens i ON i.id=x.item_id JOIN lojas l ON l.id=x.loja_id
 WHERE i.tipo='produto' AND i.deleted_at IS NULL AND i.ativo AND NOT i.possui_variacoes AND ` + where + `
), ult AS (
 SELECT b.item_id,b.loja_id,u.custo_unit custo_compra,u.origem_numero compra,u.created_at em
 FROM base b CROSS JOIN LATERAL (
  SELECT m.custo_unit,m.origem_numero,m.created_at FROM estoque_movimentos m JOIN compras cp ON cp.id=m.origem_id AND cp.deleted_at IS NULL
  WHERE m.item_id=b.item_id AND m.loja_id=b.loja_id AND m.origem='compra' AND m.tipo='entrada' AND m.custo_unit>0
   AND NOT EXISTS(SELECT 1 FROM estoque_movimentos e WHERE e.origem='estorno_compra' AND e.origem_id=m.origem_id AND e.item_id=m.item_id AND e.loja_id=m.loja_id AND (e.created_at,e.id)>(m.created_at,m.id))
  ORDER BY m.created_at DESC,m.id DESC LIMIT 1
 ) u
), c AS (
 SELECT b.*,u.custo_compra,u.compra,(u.em AT TIME ZONE 'America/Sao_Paulo')::date ultima_compra,u.em,
  ($1::date-(b.atualizado AT TIME ZONE 'America/Sao_Paulo')::date) dias,
  CASE WHEN b.reg>0 AND u.custo_compra IS NOT NULL THEN (u.custo_compra-b.reg)/b.reg*100 END alta_pct
 FROM base b LEFT JOIN ult u ON u.item_id=b.item_id AND u.loja_id=b.loja_id
), r AS (
 SELECT c.item_id,c.loja_id,c.codigo,c.produto,c.loja,c.atual,c.reg,c.custo_compra,c.compra,c.ultima_compra,c.dias,c.alta_pct,
  ` + situacao + ` situacao,c.reg<=0 AND (c.atual>0 OR c.custo_compra IS NOT NULL) sem_custo,c.alta_pct>$2::numeric subiu,c.reg>0 AND c.em>c.atualizado AND c.dias>=$3::int defasado,
  coalesce(q.orcamentos,0) orcamentos,coalesce(q.impacto,0) impacto,q.margem_atual,q.margem_nova,
  coalesce(t.abaixo,0) tabelas_abaixo,t.margem_nova margem_tabela_nova
 FROM c
 LEFT JOIN LATERAL (
  SELECT count(DISTINCT p.id)::int orcamentos,sum(y.quantidade*(c.custo_compra-c.reg)) impacto,
   (sum(y.subtotal)-sum(y.quantidade)*c.reg)/nullif(sum(y.subtotal),0)*100 margem_atual,
   (sum(y.subtotal)-sum(y.quantidade)*c.custo_compra)/nullif(sum(y.subtotal),0)*100 margem_nova
  FROM pedidos p JOIN pedido_itens y ON y.pedido_id=p.id
  WHERE c.custo_compra IS NOT NULL AND p.loja_id=c.loja_id AND y.item_id=c.item_id AND y.tipo='produto' AND p.etapa='orcamento' AND p.deleted_at IS NULL
   AND p.numero_venda IS NULL AND p.motivo_perda_id IS NULL AND (p.validade_ate IS NULL OR p.validade_ate>=$1::date)
 ) q ON true
 LEFT JOIN LATERAL (
  SELECT count(*) FILTER (WHERE ip.valor<=c.custo_compra)::int abaixo,min((ip.valor-c.custo_compra)/ip.valor*100) margem_nova
  FROM item_precos ip JOIN tabelas_preco tp ON tp.id=ip.tabela_id AND tp.ativo
  WHERE c.custo_compra IS NOT NULL AND ip.item_id=c.item_id AND ip.valor>0
   AND (NOT EXISTS(SELECT 1 FROM tabela_preco_lojas tl WHERE tl.tabela_id=tp.id) OR EXISTS(SELECT 1 FROM tabela_preco_lojas tl WHERE tl.tabela_id=tp.id AND tl.loja_id=c.loja_id))
 ) t ON true
), f AS MATERIALIZED (
 SELECT r.item_id,r.loja_id,r.codigo,r.produto,r.loja,r.situacao,round(r.reg,4) custo_registrado,round(r.custo_compra,4) custo_compra,
  round(r.alta_pct,2) alta_pct,r.ultima_compra::text ultima_compra,r.compra,r.dias,r.orcamentos,round(r.impacto,2) impacto_orcamentos,
  round(r.margem_atual,2) margem_orcamentos,round(r.margem_nova,2) margem_orcamentos_nova,r.tabelas_abaixo,round(r.margem_tabela_nova,2) margem_tabela_nova
 FROM r WHERE ` + filtro + `
) `
}

func rodarCustosCompras(subiu bool) Runner {
	return func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
		var out Saida
		alta, dias := decimal.NewFromInt(CustoAltaPadrao), CustoDiasDefasadoPadrao
		if subiu {
			if v := c.F["alta_minima"]; v != "" {
				d, err := altaMinima(v)
				if err != nil {
					return out, err
				}
				alta = d
			}
		} else {
			var err error
			if dias, err = inteiroInativos(c.F, "dias_defasado", CustoDiasDefasadoPadrao, 1, 3650); err != nil {
				return out, err
			}
		}
		b := db.NovasCondicoes().ComArgs(br.Hoje(), alta.String(), dias)
		b.Raw("true")
		if c.LojasFiltrar {
			b.Add("x.loja_id = ANY(?::uuid[])", c.Lojas)
		}
		if err := filtrosItem(ctx, tx, c, b); err != nil {
			return out, err
		}
		situacao := "CASE WHEN c.reg<=0 THEN '" + seloSemCusto + "' ELSE '" + seloDefasado + "' END"
		filtro := "r.sem_custo OR r.defasado"
		if subiu {
			situacao, filtro = "'"+seloSubiu+"'", "r.subiu"
		}
		base := custosComprasSQL(strings.Join(b.Onde, " AND "), situacao, filtro)
		// Uma execução só: o resumo e a página saem do mesmo f (MATERIALIZED). Na exportação acima do teto não busca linhas.
		limite := strconv.Itoa(c.Limite)
		if c.Exportar {
			limite = "(SELECT CASE WHEN count(*) <= " + limite + " THEN " + limite + " ELSE 0 END FROM f)"
		}
		var impacto decimal.Decimal
		var maior *decimal.Decimal
		var semCusto int
		var raw []byte
		// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros; seloSemCusto é constante
		if err := tx.QueryRow(ctx, base+fmt.Sprintf(`SELECT count(*)::int,coalesce(sum(impacto_orcamentos),0),max(alta_pct),count(*) FILTER (WHERE situacao='`+seloSemCusto+`')::int,
 (SELECT coalesce(jsonb_agg(to_jsonb(p) ORDER BY ord),'[]'::jsonb) FROM (SELECT f.*,row_number() OVER (ORDER BY %s %s NULLS LAST,produto,item_id,loja_id) ord FROM f ORDER BY ord LIMIT %s OFFSET %d -- janela:ok motor de relatórios: limite pode ser subconsulta de exportação
 ) p) FROM f`, c.OrdemSQL, c.Direcao(), limite, c.Offset), b.Args...).
			Scan(&out.Total, &impacto, &maior, &semCusto, &raw); err != nil {
			return out, err
		}
		if c.Exportar && out.Total > c.Limite {
			return out, nil
		}
		if subiu {
			cartao := "—"
			if maior != nil {
				cartao = maior.StringFixed(2)
			}
			out.Cartoes = []RelatorioCartao{{Rotulo: "Produtos com custo acima", Valor: strconv.Itoa(out.Total), Tipo: "numero", Detalhe: "alta acima de " + alta.StringFixed(2) + "%", Custo: true},
				{Rotulo: "Custo a mais nos orçamentos", Valor: impacto.StringFixed(2), Tipo: "dinheiro", Detalhe: "orçamentos abertos, com o custo novo", Custo: true},
				{Rotulo: "Maior alta (%)", Valor: cartao, Custo: true}}
		} else {
			out.Cartoes = []RelatorioCartao{{Rotulo: "Produtos defasados", Valor: strconv.Itoa(out.Total), Tipo: "numero", Custo: true},
				{Rotulo: "Sem custo", Valor: strconv.Itoa(semCusto), Tipo: "numero", Detalhe: "produtos com saldo ou compra e custo zero", Custo: true}}
		}
		out.AcoesCusto = true
		var pagina []map[string]any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&pagina); err != nil {
			return out, err
		}
		for _, l := range pagina {
			delete(l, "ord")
			out.Linhas = append(out.Linhas, linhaJSON(l))
		}
		return out, nil
	}
}

// acoesCusto monta, na ordem das linhas, o que a tela precisa para atualizar o custo pelo fluxo de reavaliação.
func acoesCustoDe(linhas []map[string]string) []RelatorioCustoAcao {
	out := make([]RelatorioCustoAcao, 0, len(linhas))
	for _, l := range linhas {
		out = append(out, RelatorioCustoAcao{ItemID: l["item_id"], LojaID: l["loja_id"], Produto: l["produto"], Loja: l["loja"],
			CustoAtual: l["custo_registrado"], CustoSugerido: l["custo_compra"], PodeAtualizar: l["custo_compra"] != ""})
	}
	return out
}

// altaMinima lê a porcentagem digitada no filtro por num.Texto («1.000», «12,5» ou «12.5»; DUP-121), de 0 a 1000.
func altaMinima(v string) (decimal.Decimal, error) {
	d, ok := num.Texto(v)
	if !ok || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(1000)) {
		return decimal.Zero, apperr.Invalid(map[string]string{"alta_minima": "Informe uma porcentagem de 0 a 1000."})
	}
	return d, nil
}
