package relatorios

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/vendas"
)

func relatorioVendas() *Def {
	d := &Def{Perms: []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, AceitaLoja: true, Run: rodarVendas,
		Info: RelatorioInfo{ID: "vendas", Grupo: GrupoVendas, Titulo: "Relatório de vendas", Descricao: "Vendas do período, custos e formas de pagamento.", OrdemPadrao: "data", AbreGerado: true}, PeriodoMes: true}
	for _, f := range []struct{ id, nome, tipo string }{
		{"de", "Data da venda de", TipoData}, {"ate", "Data da venda até", TipoData}, {"entrega_de", "Data de entrega de", TipoData}, {"entrega_ate", "Data de entrega até", TipoData},
		{"cliente_id", "Cliente", TipoTexto}, {"item_id", "Produto", TipoTexto}, {"servico_id", "Serviço", TipoTexto}, {"vendedor_id", "Vendedor", TipoPessoa}, {"situacao_id", "Situação", TipoTexto}, {"canal_id", "Canal", TipoTexto}, {"forma_id", "Forma de pagamento", TipoTexto}, {"transportadora_id", "Transportadora", TipoTexto}, {"centro_custo_id", "Centro de custo", TipoTexto}, {"bairro", "Bairro", TipoTexto}} {
		d.Info.Filtros = append(d.Info.Filtros, RelatorioFiltro{ID: f.id, Rotulo: f.nome, Tipo: f.tipo})
	}
	d.Info.Filtros = append(d.Info.Filtros, RelatorioFiltro{ID: "tipo", Rotulo: "Tipo", Tipo: TipoEscolha, Opcoes: []RelatorioOpcao{{"produto", "Produtos"}, {"servico", "Serviços"}}})
	for _, f := range []struct{ id, nome string }{{"considerar_frete", "Considerar frete"}, {"considerar_devolucoes", "Considerar devoluções"}, {"detalhado", "Exibir relatório detalhado"}, {"exibir_canal", "Exibir canal de venda"}} {
		d.Info.Filtros = append(d.Info.Filtros, RelatorioFiltro{ID: f.id, Rotulo: f.nome, Tipo: TipoEscolha, Opcoes: []RelatorioOpcao{{"sim", "Sim"}, {"nao", "Não"}}})
	}
	for _, c := range []struct {
		id, nome, tipo, ordem string
		padrao, custo         bool
	}{
		{"cliente", "Cliente", TipoTexto, "cliente", true, false}, {"data", "Data", TipoData, "data", true, false}, {"entrega", "Prazo de entrega", TipoData, "entrega", true, false}, {"situacao", "Situação", TipoSelo, "situacao", true, false}, {"valor", "Valor", TipoDinheiro, "valor", true, false},
		{"loja", "Loja", TipoTexto, "loja", false, false}, {"numero", "Nº", TipoNumero, "numero", false, false}, {"horario", "Horário", TipoTexto, "", false, false}, {"custo", "Valor custo", TipoDinheiro, "custo", false, true}, {"bairro", "Bairro", TipoTexto, "bairro", false, false}, {"canal", "Canal", TipoTexto, "canal", false, false},
		{"markup", "Markup", TipoNumero, "markup", false, true}, {"margem_venda", "Margem", TipoNumero, "margem_venda", false, true}} {
		d.Info.Colunas = append(d.Info.Colunas, RelatorioColuna{ID: c.id, Titulo: c.nome, Tipo: c.tipo, Ordem: c.ordem, Padrao: c.padrao, Custo: c.custo})
	}
	return d
}

func rodarVendas(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	b := &db.Condicoes{}
	if err := filtrosVenda(ctx, tx, c, b); err != nil {
		return out, err
	}
	// Filtros só deste relatório. Tabelas e colunas vêm de listas fixas; os ids são sempre parâmetros.
	for _, id := range []string{"forma_id", "item_id", "servico_id"} {
		v := c.F[id]
		if v == "" {
			continue
		}
		if err := confereTexto(ctx, tx, v, id); err != nil {
			return out, err
		}
		if id == "forma_id" {
			b.Add("EXISTS(SELECT 1 FROM pedido_parcelas x WHERE x.pedido_id=p.id AND x.forma_id=?)", v)
		} else {
			b.Add("EXISTS(SELECT 1 FROM pedido_itens x JOIN itens i ON i.id=x.item_id WHERE x.pedido_id=p.id AND (x.item_id=? OR i.pai_id=?))", v)
		}
	}
	if v := c.F["bairro"]; v != "" {
		b.Add("e.bairro ILIKE ?", db.Contem(v))
	}
	valor := "p.total"
	custo := "coalesce(ic.custo,0)"
	if c.F["considerar_frete"] == "nao" {
		valor += "-p.frete"
	}
	if c.F["considerar_devolucoes"] == "sim" {
		valor += "-coalesce(dv.valor,0)"
		custo += "-coalesce(dc.custo,0)"
	}
	// Subconsultas partem da venda já limitada às lojas permitidas. Devoluções também exigem a mesma loja.
	base := ` WITH v AS (SELECT p.id,p.numero_venda numero,coalesce(p.data_venda::text,'') data,coalesce(p.prazo_entrega::text,'') entrega,
 coalesce(nullif(cl.razao_social,''),cl.nome,'Consumidor') cliente,s.nome situacao,l.nome loja,coalesce(e.bairro,'') bairro,coalesce(ca.nome,'') canal,
 to_char(p.created_at AT TIME ZONE 'America/Sao_Paulo','HH24:MI') horario,` + valor + ` valor,` + custo + ` custo,p.frete,
 p.total_produtos+p.total_servicos+p.frete-p.total+coalesce(ic.desconto,0) desconto,coalesce(ic.sem_custo,false) sem_custo
 FROM pedidos p JOIN situacoes_pedido s ON s.id=p.situacao_venda_id JOIN lojas l ON l.id=p.loja_id
 LEFT JOIN pessoas cl ON cl.id=p.cliente_id LEFT JOIN canais_venda ca ON ca.id=p.canal_id
 ` + endereco.Lateral("e", "p.cliente_id", endereco.Bairro) + `
 LEFT JOIN LATERAL(SELECT sum(x.quantidade*x.custo_unit) custo,sum(x.quantidade*x.valor_unit-x.subtotal) desconto,bool_or(x.tipo='produto' AND x.custo_unit=0) sem_custo FROM pedido_itens x WHERE x.pedido_id=p.id)ic ON true
 LEFT JOIN LATERAL(SELECT sum(d.valor) valor FROM devolucoes d WHERE d.pedido_id=p.id AND d.loja_id=p.loja_id)dv ON true
 LEFT JOIN LATERAL(SELECT sum(x.quantidade*i.custo_unit) custo FROM devolucoes d JOIN devolucao_itens x ON x.devolucao_id=d.id JOIN pedido_itens i ON i.pedido_id=p.id AND i.ordem=x.pedido_ordem WHERE d.pedido_id=p.id AND d.loja_id=p.loja_id)dc ON true
 WHERE ` + strings.Join(b.Onde, " AND ") + `) `
	var total, custos, desc, frete decimal.Decimal
	var sem bool
	err := tx.QueryRow(ctx, base+"SELECT count(*)::int,coalesce(sum(valor),0),coalesce(sum(custo),0),coalesce(sum(desconto),0),coalesce(sum(frete),0),coalesce(bool_or(sem_custo),false) FROM v", b.Args...).Scan(&out.Total, &total, &custos, &desc, &frete, &sem)
	if err != nil {
		return out, err
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	ticket := decimal.Zero
	if out.Total > 0 {
		ticket = total.Div(decimal.NewFromInt(int64(out.Total)))
	}
	lucro := total.Sub(custos)
	aviso := ""
	if sem {
		aviso = " · Há itens sem custo"
	}
	out.Cartoes = []RelatorioCartao{{Rotulo: "Valor total", Valor: total.StringFixed(2), Tipo: "dinheiro", Detalhe: detalheVendasTicket(out.Total, br.Moeda(ticket.StringFixed(2)))}, {Rotulo: "Custos", Valor: custos.StringFixed(2), Detalhe: fmt.Sprintf("R$ %s em descontos · R$ %s de frete%s", br.Moeda(desc.StringFixed(2)), br.Moeda(frete.StringFixed(2)), aviso), Tipo: "dinheiro", Custo: true}, {Rotulo: "Lucro", Valor: lucro.StringFixed(2), Detalhe: detalheLucro(total, custos) + aviso, Tipo: "dinheiro", Custo: true}}
	// Rateia ajustes por forma; vendas sem parcelas aparecem em Não informado.
	rows, err := tx.Query(ctx, base+`SELECT coalesce(f.nome,'Não informado'),sum(v.valor*pp.valor/nullif(ps.total,0))::text FROM v JOIN pedido_parcelas pp ON pp.pedido_id=v.id JOIN LATERAL(SELECT sum(x.valor) total FROM pedido_parcelas x WHERE x.pedido_id=v.id)ps ON true LEFT JOIN formas_pagamento f ON f.id=pp.forma_id WHERE ps.total<>0 GROUP BY f.nome UNION ALL SELECT 'Não informado',sum(v.valor)::text FROM v WHERE NOT EXISTS(SELECT 1 FROM pedido_parcelas x WHERE x.pedido_id=v.id HAVING sum(x.valor)<>0) HAVING count(*)>0`, b.Args...)
	if err != nil {
		return out, err
	}
	out.Pagamentos = []RelatorioCartao{}
	for rows.Next() {
		var nome, val string
		if err := rows.Scan(&nome, &val); err != nil {
			rows.Close()
			return out, err
		}
		n := num.DecOuZero(val)
		agrupado := false
		for i, p := range out.Pagamentos {
			if p.Rotulo == nome {
				anterior := num.DecOuZero(p.Valor)
				out.Pagamentos[i].Valor = anterior.Add(n).StringFixed(2)
				agrupado = true
				break
			}
		}
		if !agrupado {
			out.Pagamentos = append(out.Pagamentos, RelatorioCartao{Rotulo: nome, Valor: n.StringFixed(2)})
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	// Compensa o arredondamento do rateio para as formas fecharem com o cartão.
	soma := decimal.Zero
	for _, p := range out.Pagamentos {
		n := num.DecOuZero(p.Valor)
		soma = soma.Add(n)
	}
	if len(out.Pagamentos) > 0 {
		i := len(out.Pagamentos) - 1
		n := num.DecOuZero(out.Pagamentos[i].Valor)
		out.Pagamentos[i].Valor = n.Add(total.Sub(soma)).StringFixed(2)
	}
	if c.F["detalhado"] == "nao" && !c.Exportar {
		return out, nil
	}
	dir := c.Direcao()
	if c.OrdemSQL == "markup" || c.OrdemSQL == "margem_venda" {
		dir += " NULLS LAST"
	}
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(r) FROM (SELECT v.*, round((valor-custo)*100/nullif(custo,0),2) markup, CASE WHEN custo <> 0 THEN round((valor-custo)*100/nullif(valor,0),2) END margem_venda FROM v ORDER BY %s %s,numero %s,id%s) r ORDER BY %s %s,numero %s,id", c.OrdemSQL, dir, c.Direcao(), c.SQLJanela(), c.OrdemSQL, dir, c.Direcao()), b.Args)
	return out, err
}

func detalheLucro(valor, custo decimal.Decimal) string {
	lucro := valor.Sub(custo)
	markup, margem := "—", "—"
	if !custo.IsZero() {
		markup = br.Moeda(lucro.Div(custo).Mul(decimal.NewFromInt(100)).StringFixed(2)) + "%"
	}
	if !custo.IsZero() && !valor.IsZero() {
		margem = br.Moeda(lucro.Div(valor).Mul(decimal.NewFromInt(100)).StringFixed(2)) + "%"
	}
	return "Markup " + markup + " · Margem " + margem
}

// filtrosVenda monta as condições comuns dos relatórios de vendas: venda concretizada, não excluída, lojas do usuário,
// os ids conferidos sob RLS, o período (padrão: o mês atual) e as condições que a lista de vendas também usa.
func filtrosVenda(ctx context.Context, tx pgx.Tx, c Consulta, b *db.Condicoes) error {
	b.Raw("p.deleted_at IS NULL AND " + vendas.CondicaoEtapaVendaSQL + " AND s.lanca_financeiro")
	if c.LojasFiltrar {
		b.Add("p.loja_id = ANY(?::uuid[])", c.Lojas)
	}
	// PERM-05: o relatório herda o escopo de registro da fonte (um vendedor «só os meus» vê as próprias vendas).
	if err := aplicarEscopo(ctx, tx, b, acesso.DomVendas, "p"); err != nil {
		return err
	}
	colunas := map[string]string{"transportadora_id": "p.transportadora_id", "situacao_id": "p.situacao_venda_id"}
	for _, id := range []string{"cliente_id", "transportadora_id", "vendedor_id", "situacao_id", "canal_id", "centro_custo_id"} {
		v := c.F[id]
		if v == "" {
			continue
		}
		if err := confereTexto(ctx, tx, v, id); err != nil {
			return err
		}
		if col, ok := colunas[id]; ok {
			b.Add(col+"=?", v)
		}
		// cliente, vendedor, centro de custo e canal entram por vendas.CondicoesPedido, abaixo.
	}
	hoje := br.HojeData()
	de, ate := c.F["de"], c.F["ate"]
	if de == "" && ate == "" {
		de = hoje.Format("2006-01") + "-01"
		ate = br.FimMes(hoje).Format("2006-01-02")
	}
	for _, f := range []struct{ col, op, v string }{{"p.data_venda", ">=", de}, {"p.data_venda", "<=", ate}, {"p.prazo_entrega", ">=", c.F["entrega_de"]}, {"p.prazo_entrega", "<=", c.F["entrega_ate"]}} {
		if f.v != "" {
			b.Add(f.col+f.op+"?::date", f.v)
		}
	}
	return vendas.CondicoesPedido(vendas.FiltroPedidos{ClienteID: c.F["cliente_id"], VendedorID: c.F["vendedor_id"], CentroCustoID: c.F["centro_custo_id"], CanalID: c.F["canal_id"], Tipo: c.F["tipo"]}, b.Add).Err()
}

// jsonLinhas roda uma consulta que devolve uma linha JSON por registro e as lê como texto por chave.
func jsonLinhas(ctx context.Context, tx pgx.Tx, sql string, args []any) ([]map[string]string, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]string
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var vals map[string]any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&vals); err != nil {
			return nil, err
		}
		out = append(out, linhaJSON(vals))
	}
	return out, rows.Err()
}

func linhaJSON(vals map[string]any) map[string]string {
	linha := make(map[string]string, len(vals))
	for k, v := range vals {
		if v != nil {
			linha[k] = fmt.Sprint(v)
		}
	}
	return linha
}
