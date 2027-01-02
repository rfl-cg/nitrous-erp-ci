package relatorios

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/db"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/vendas"
)

func orcamentosRelatorio() *Def {
	d := relatorioVendas()
	d.Info.ID, d.Info.Titulo, d.Info.Descricao = "orcamentos", "Orçamentos", "Orçamentos abertos e convertidos no período."
	d.Perms = []string{"relatorios.vendas.ver", "vendas.orcamentos.ver"}
	d.Info.OrdemDesc = true
	d.Info.Filtros = filtrosR12(d.Info.Filtros, "de", "ate", "tipo", "cliente_id", "vendedor_id", "centro_custo_id", "situacao_id")
	d.Info.Colunas = colunasR12(d.Info.Colunas, "cliente", "data", "entrega", "situacao", "valor", "numero", "loja")
	for i := range d.Info.Filtros {
		if d.Info.Filtros[i].ID == "de" {
			d.Info.Filtros[i].Rotulo = "Período de"
		}
		if d.Info.Filtros[i].ID == "ate" {
			d.Info.Filtros[i].Rotulo = "Período até"
		}
	}
	for i := range d.Info.Colunas {
		if d.Info.Colunas[i].ID == "entrega" {
			d.Info.Colunas[i].Titulo = "Previsão de entrega"
		}
	}
	// OE-04: motivo da perda do orçamento, como filtro e como coluna
	d.Info.Filtros = append(d.Info.Filtros, RelatorioFiltro{ID: "motivo_perda_id", Rotulo: "Motivo da perda", Tipo: TipoTexto})
	d.Info.Colunas = append(d.Info.Colunas, RelatorioColuna{ID: "motivo", Titulo: "Motivo da perda", Tipo: "texto", Ordenavel: true, Ordem: "motivo"})
	d.Run = rodarOrcamentos
	return d
}

func filtrosR12(fs []RelatorioFiltro, ids ...string) []RelatorioFiltro {
	var out []RelatorioFiltro
	for _, f := range fs {
		for _, id := range ids {
			if f.ID == id {
				out = append(out, f)
			}
		}
	}
	return out
}
func colunasR12(cs []RelatorioColuna, ids ...string) []RelatorioColuna {
	var out []RelatorioColuna
	for _, id := range ids {
		for _, c := range cs {
			if c.ID == id {
				out = append(out, c)
			}
		}
	}
	return out
}

// filtrosDocumento mantém a semântica da lista: orçamento convertido conserva número e data originais.
func filtrosDocumento(ctx context.Context, tx pgx.Tx, c Consulta, b *db.Condicoes, orc bool) error {
	b.Raw("p.deleted_at IS NULL")
	if c.LojasFiltrar {
		b.Add("p.loja_id=ANY(?::uuid[])", c.Lojas)
	}
	data, sit := "p.data_venda", "p.situacao_venda_id"
	if orc {
		data, sit = "p.data_orcamento", "p.situacao_orcamento_id"
		b.Raw("p.numero_orcamento IS NOT NULL")
	}
	// PERM-05: o relatório herda o escopo da fonte: o orçamento é do vendedor dele; a devolução (alias d na consulta) herda o do pedido.
	if orc {
		if err := aplicarEscopo(ctx, tx, b, acesso.DomOrcamentos, "p"); err != nil {
			return err
		}
	} else if err := aplicarEscopo(ctx, tx, b, acesso.DomDevolucoes, "d"); err != nil {
		return err
	}
	for _, id := range []string{"cliente_id", "vendedor_id", "centro_custo_id", "situacao_id", "canal_id", "transportadora_id", "forma_id"} {
		if v := c.F[id]; v != "" {
			if err := confereTexto(ctx, tx, v, id); err != nil {
				return err
			}
			if id == "situacao_id" {
				b.Add(sit+"=?", v)
			}
			if id == "transportadora_id" {
				b.Add("p.transportadora_id=?", v)
			}
			if id == "forma_id" {
				b.Add("EXISTS(SELECT 1 FROM pedido_parcelas pp WHERE pp.pedido_id=p.id AND pp.forma_id=?)", v)
			}
		}
	}
	if err := vendas.CondicoesPedido(vendas.FiltroPedidos{ClienteID: c.F["cliente_id"], VendedorID: c.F["vendedor_id"], CentroCustoID: c.F["centro_custo_id"], CanalID: c.F["canal_id"], Tipo: c.F["tipo"]}, b.Add).Err(); err != nil {
		return err
	}
	if c.F["de"] != "" {
		b.Add(data+">=?::date", c.F["de"])
	}
	if c.F["ate"] != "" {
		b.Add(data+"<=?::date", c.F["ate"])
	}
	return nil
}

func rodarOrcamentos(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	b := &db.Condicoes{}
	if err := filtrosDocumento(ctx, tx, c, b, true); err != nil {
		return out, err
	}
	if v := c.F["motivo_perda_id"]; v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return out, fmt.Errorf("motivo_perda_id inválido")
		}
		if err := confere(ctx, tx, id, "motivo_perda_id"); err != nil {
			return out, err
		}
		b.Add("p.motivo_perda_id=?", v)
	}
	base := `WITH r AS (SELECT p.id,coalesce(m.nome,'') motivo,p.numero_orcamento numero,coalesce(nullif(cl.razao_social,''),cl.nome,'Consumidor') cliente,p.data_orcamento::text data,coalesce(p.prazo_entrega::text,'') entrega,s.nome situacao,p.total valor,l.nome loja FROM pedidos p JOIN lojas l ON l.id=p.loja_id LEFT JOIN pessoas cl ON cl.id=p.cliente_id JOIN situacoes_pedido s ON s.id=p.situacao_orcamento_id LEFT JOIN motivos_perda m ON m.id=p.motivo_perda_id WHERE ` + strings.Join(b.Onde, " AND ") + `) `
	var total decimal.Decimal
	if err := tx.QueryRow(ctx, base+"SELECT count(*)::int,coalesce(sum(valor),0) FROM r", b.Args...).Scan(&out.Total, &total); err != nil {
		return out, err
	}
	media := decimal.Zero
	if out.Total > 0 {
		media = total.Div(decimal.NewFromInt(int64(out.Total)))
	}
	out.Cartoes = []RelatorioCartao{{Rotulo: "Quantidade", Valor: fmt.Sprint(out.Total), Tipo: "numero", Detalhe: "orçamentos no período"}, {Rotulo: "Total", Valor: total.StringFixed(2), Tipo: "dinheiro", Detalhe: "valor total dos orçamentos"}, {Rotulo: "Média", Valor: media.StringFixed(2), Tipo: "dinheiro", Detalhe: "valor médio por orçamento"}}
	return linhasR12(ctx, tx, c, base, b, out)
}

func devolucoesRelatorio() *Def {
	d := relatorioVendas()
	d.Info.ID, d.Info.Titulo, d.Info.Descricao = "devolucoes", "Devoluções", "Trocas e devoluções do período."
	d.Perms = []string{"relatorios.vendas.ver", "vendas.devolucoes.ver"}
	d.Info.Filtros = filtrosR12(d.Info.Filtros, "de", "ate", "tipo", "canal_id", "cliente_id", "item_id", "vendedor_id", "situacao_id", "forma_id", "transportadora_id", "centro_custo_id", "detalhado")
	d.Info.Colunas = colunasR12(d.Info.Colunas, "cliente", "data", "horario", "situacao", "valor", "loja", "numero", "custo")
	for i := range d.Info.Colunas {
		switch d.Info.Colunas[i].ID {
		case "horario":
			d.Info.Colunas[i].Padrao = true
		case "valor":
			d.Info.Colunas[i].Titulo = "Valor total"
		case "numero":
			d.Info.Colunas[i].Titulo = "Código"
		}
	}
	d.Run = rodarDevolucoes(false)
	return d
}
func produtosDevolvidos() *Def {
	d := produtosVendidos()
	d.Info.ID, d.Info.Titulo, d.Info.Descricao = "produtos-devolvidos", "Produtos devolvidos", "Uma linha por produto devolvido."
	d.Perms = []string{"relatorios.vendas.ver", "vendas.devolucoes.ver"}
	d.Info.Filtros = filtrosR12(d.Info.Filtros, "de", "ate", "tipo", "cliente_id", "grupo_id", "item_id", "vendedor_id", "situacao_id", "canal_id", "fornecedor_id", "centro_custo_id", "considerar_frete")
	d.Info.Colunas = colunasR12(d.Info.Colunas, "produto", "quantidade", "custo_medio", "custo_total", "valor_total", "lucro", "codigo", "barras", "valor_medio", "desconto", "frete")
	d.Run = rodarDevolucoes(true)
	d.ChaveProduto = "id" // a coluna do produto vem de produtosVendidos
	return d
}

// Valores vêm do documento de devolução; vale-compra e estorno não duplicam o valor financeiro.
func rodarDevolucoes(produtos bool) Runner {
	return func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
		var out Saida
		b := &db.Condicoes{}
		if err := filtrosDocumento(ctx, tx, c, b, false); err != nil {
			return out, err
		}
		b.Raw("d.loja_id=p.loja_id")
		if produtos {
			b.Raw("x.tipo='produto'")
		}
		if err := filtrosItem(ctx, tx, c, b); err != nil {
			return out, err
		}
		from := ` FROM devolucoes d JOIN pedidos p ON p.id=d.pedido_id JOIN devolucao_itens di ON di.devolucao_id=d.id JOIN pedido_itens x ON x.pedido_id=p.id AND x.ordem=di.pedido_ordem JOIN itens i ON i.id=x.item_id JOIN lojas l ON l.id=d.loja_id LEFT JOIN pessoas cl ON cl.id=d.cliente_id LEFT JOIN situacoes_pedido s ON s.id=p.situacao_venda_id WHERE ` + strings.Join(b.Onde, " AND ")
		// Com filtro de item, a linha mostra só os itens casados; o valor do documento inteiro sairia errado.
		valor := "d.valor"
		if temFiltroItem(c) {
			valor = "sum(di.valor)"
		}
		selectSQL := `SELECT d.id,d.codigo numero,coalesce(nullif(cl.razao_social,''),cl.nome,'Consumidor') cliente,(d.created_at AT TIME ZONE 'America/Sao_Paulo')::date::text data,to_char(d.created_at AT TIME ZONE 'America/Sao_Paulo','HH24:MI') horario,coalesce(s.nome,'') situacao,l.nome loja,` + valor + ` valor,round(sum(di.quantidade*x.custo_unit),2) custo` + from + ` GROUP BY d.id,cl.id,s.id,l.id`
		if produtos {
			selectSQL = `SELECT i.id,i.nome produto,i.codigo,coalesce(i.codigo_barras,'') barras,sum(di.quantidade) qtd,sum(di.quantidade*x.custo_unit) custo,sum(di.valor) valor,sum(di.quantidade*x.valor_unit-di.valor) desconto,0::numeric frete` + from + ` GROUP BY i.id`
			selectSQL = `SELECT g.*,app_casas(qtd,3) quantidade,round(custo/nullif(qtd,0),2) custo_medio,round(custo,2) custo_total,round(valor,2) valor_total,round(valor/nullif(qtd,0),2) valor_medio,round(valor-custo,2) lucro FROM (` + selectSQL + `) g`
		}
		base := "WITH r AS (" + selectSQL + ") "
		if err := tx.QueryRow(ctx, base+"SELECT count(*)::int FROM r", b.Args...).Scan(&out.Total); err != nil {
			return out, err
		}
		if c.F["detalhado"] == "nao" && !c.Exportar {
			return out, nil
		}
		return linhasR12(ctx, tx, c, base, b, out)
	}
}
func temFiltroItem(c Consulta) bool {
	for _, id := range idsFiltroItem {
		if c.F[id] != "" {
			return true
		}
	}
	return false
}

func linhasR12(ctx context.Context, tx pgx.Tx, c Consulta, base string, b *db.Condicoes, out Saida) (Saida, error) {
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	var err error
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(r) FROM r ORDER BY %s %s,id%s", c.OrdemSQL, c.Direcao(), c.SQLJanela()), b.Args)
	return out, err
}
