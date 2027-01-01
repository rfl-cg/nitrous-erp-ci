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
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/vendas"
)

func relatorioComissoes(tipo string) *Def {
	id, titulo, grupo := "comissoes-produtos", "Comissões por produto", GrupoVendas
	if tipo == "servico" {
		id, titulo = "comissoes-servicos", "Comissões por serviço"
	}
	if tipo == "financeira" {
		id, titulo, grupo = "comissao-financeira", "Comissão financeira", GrupoFinanceiro
	}
	perm := "relatorios.vendas.ver"
	if tipo == "financeira" {
		perm = "relatorios.financeiro.ver"
	}
	d := &Def{Perms: []string{perm, "vendas.comissoes.ver|vendas.comissoes.todos"}, AceitaLoja: true, PeriodoMes: true, Run: rodarComissoes(tipo), Info: RelatorioInfo{
		ID: id, Titulo: titulo, Grupo: grupo, Descricao: "Comissões calculadas pelas mesmas regras de Vendas, com recebimentos parciais e devoluções.", AbreGerado: true, OrdemPadrao: "vendedor",
		Filtros: filtrosComissoes(tipo),
		Colunas: colunasDe([]colunaDef{
			{"produto", "Produto / serviço", TipoTexto, "produto", true, false}, {"vendedor", "Vendedor", TipoTexto, "vendedor", true, false},
			{"data", "Data", TipoData, "data", true, false}, {"numero", "Nº da venda", TipoNumero, "numero", true, false},
			{"base", "Valor total", TipoDinheiro, "base", true, false}, {"comissao", "Comissão liberada", TipoDinheiro, "comissao", true, false},
			{"recebido", "Valor recebido", TipoDinheiro, "recebido", false, false},
			{"percentual", "Comissão integral (%)", TipoNumero, "percentual", false, false},
			{"bruta", "Comissão bruta", TipoDinheiro, "bruta", false, false},
			{"pendente", "Comissão pendente", TipoDinheiro, "pendente", true, false},
			{"regra", "Regra", TipoTexto, "regra", true, false}, {"loja", "Loja", TipoTexto, "loja", false, false}, {"cliente", "Cliente", TipoTexto, "cliente", false, false},
			{"fechado_em", "Fechado em", TipoData, "fechado_em", false, false}, // COMIS-01: data do fechamento de comissões da venda (fora das colunas padrão)
		})}}
	if tipo != "financeira" { // a financeira lista eventos de recebimento, não produtos
		d.ColunaProduto, d.ChaveProduto = "produto", "_item"
	}
	return d
}

func rodarComissoes(tipo string) Runner {
	return func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
		out := Saida{Linhas: []map[string]string{}}
		if acesso.Restrito(ctx, acesso.ClasseComissao) { // PERM-17: o relatório inteiro (cartões e totais) é de comissão
			return out, apperr.Forbidden("O seu acesso não permite consultar comissões.")
		}
		if tipo != "financeira" && c.F["comissao_percentual"] != "sim" && c.F["comissao_valor"] == "nao" {
			return out, apperr.InvalidMsg("Escolha ao menos uma forma de exibir a comissão.")
		}
		for _, par := range [][2]string{{"entrega_de", "entrega_ate"}, {"competencia_de", "competencia_ate"}} {
			if c.F[par[0]] != "" && c.F[par[1]] != "" && c.F[par[0]] > c.F[par[1]] {
				return out, apperr.InvalidMsg("A data final deve ser posterior ou igual à inicial.")
			}
		}
		if c.F["valor_de"] != "" && c.F["valor_ate"] != "" {
			de, err := valorFiltro("valor_de", c.F["valor_de"])
			if err != nil {
				return out, err
			}
			ate, err := valorFiltro("valor_ate", c.F["valor_ate"])
			if err != nil {
				return out, err
			}
			if de.GreaterThan(ate) {
				return out, apperr.InvalidMsg("O valor final deve ser maior ou igual ao inicial.")
			}
		}
		periodo, detalhes, err := vendas.ComissoesDetalhadasTx(ctx, tx, vendas.FiltroComissoes{De: c.F["de"], Ate: c.F["ate"], VendedorID: c.F["vendedor_id"], LojaID: c.F["loja_id"]}, c.F["considerar_frete"] == "sim")
		if err != nil {
			return out, err
		}
		// Seleciona os documentos e itens sob a mesma transação RLS do motor.
		b := &db.Condicoes{}
		b.Raw("p.deleted_at IS NULL AND p.etapa='venda'")
		b.Add("coalesce(p.data_venda,p.created_at::date)<=?::date", periodo.Ate)
		for _, campo := range []string{"cliente_id", "vendedor_id", "situacao_id", "canal_id", "centro_custo_id"} {
			if v := c.F[campo]; v != "" {
				if tipo == "financeira" && campo == "centro_custo_id" {
					continue
				}
				if err := confereTexto(ctx, tx, v, campo); err != nil {
					return out, err
				}
				col := campo
				if campo == "situacao_id" {
					col = "situacao_venda_id"
				}
				b.Add("p."+col+"=?::uuid", v)
			}
		}
		for _, f := range []struct{ campo, op string }{{"entrega_de", ">="}, {"entrega_ate", "<="}} {
			if v := c.F[f.campo]; v != "" {
				b.Add("p.prazo_entrega"+f.op+"?::date", v)
			}
		}
		if err := filtrosItem(ctx, tx, c, b); err != nil {
			return out, err
		}
		if v := c.F["tipo"]; v != "" {
			b.Add("x.tipo=?", v)
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT p.id,x.item_id FROM pedidos p JOIN pedido_itens x ON x.pedido_id=p.id JOIN itens i ON i.id=x.item_id WHERE `+strings.Join(b.Onde, " AND "), b.Args...)
		if err != nil {
			return out, err
		}
		selecionados := map[string]bool{}
		for rows.Next() {
			var pedido, item uuid.UUID
			if err := rows.Scan(&pedido, &item); err != nil {
				rows.Close()
				return out, err
			}
			selecionados[pedido.String()+item.String()] = true
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return out, err
		}
		eventos, err := filtrarEventosComissao(ctx, tx, c, tipo)
		if err != nil {
			return out, err
		}
		base, com, pendente, bruta, pesoPercentual := decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
		linhas := []map[string]string{}
		for _, l := range detalhes {
			if tipo == "financeira" && eventos != nil && !eventos[l.PedidoID.String()+l.Evento] && !(strings.HasPrefix(l.Evento, "1") && eventos[l.PedidoID.String()+"venda"]) {
				continue
			}
			if v := c.F["regra_liberacao"]; v != "" && v != l.Regra {
				continue
			}
			if v := c.F["situacao_comissao"]; (v == "pendente" && !l.Pendente) || (v == "liberada" && l.Pendente) {
				continue
			}
			if !selecionados[l.PedidoID.String()+l.ItemID.String()] {
				continue
			}
			if tipo != "financeira" && (l.Tipo != tipo || l.Pendente) {
				continue
			}
			b := num.DecOuZero(l.Base)
			cm := num.DecOuZero(l.Comissao)
			pend := "0.00"
			if l.Pendente {
				pend = l.Comissao
				pendente = pendente.Add(cm)
				cm = decimal.Zero
				b = decimal.Zero
			}
			br := decimal.Max(cm, decimal.Zero)
			if l.Pendente {
				br = num.DecOuZero(pend)
			}
			bruta = bruta.Add(br)
			taxa := num.DecOuZero(l.Percentual)
			pesoPercentual = pesoPercentual.Add(b.Mul(taxa))
			base = base.Add(b)
			com = com.Add(cm)
			linhas = append(linhas, map[string]string{"produto": l.Produto, "percentual": l.Percentual, "vendedor": l.Vendedor, "data": l.Data, "numero": strconv.FormatInt(l.Numero, 10), "base": b.StringFixed(2), "_item": l.ItemID.String(), "_pedido": l.PedidoID.String(), "_evento": l.Evento, "comissao": cm.StringFixed(2), "bruta": br.StringFixed(2), "pendente": pend, "recebido": l.Recebido, "regra": l.Regra, "loja": l.Loja, "cliente": l.Cliente})
		}

		// COMIS-01: «Fechado em» vem do fechamento de comissões (o mesmo que o motor de Vendas grava); venda sem fechamento fica em branco.
		ids := make([]uuid.UUID, 0, len(linhas))
		for _, l := range linhas {
			if id, err := uuid.Parse(l["_pedido"]); err == nil {
				ids = append(ids, id)
			}
		}
		fechados, err := vendas.FechamentosDosPedidosTx(ctx, tx, ids)
		if err != nil {
			return out, err
		}
		for _, l := range linhas {
			if id, err := uuid.Parse(l["_pedido"]); err == nil {
				l["fechado_em"] = fechados[id]
			}
		}

		// Agrupa produtos por item e vendedor; na visão financeira preserva a data do evento.
		agrupadas := []map[string]string{}
		indices := map[string]int{}
		for _, l := range linhas {
			chave := l["vendedor"] + "|" + l["_item"]
			if tipo == "financeira" {
				chave = l["_pedido"] + "|" + l["_evento"]
			}
			if idx, ok := indices[chave]; ok {
				if tipo != "financeira" {
					// Um grupo com várias vendas não herda os dados da primeira.
					g := agrupadas[idx]
					if g["numero"] != l["numero"] || g["data"] != l["data"] {
						g["numero"], g["data"] = "", ""
					}
					for _, campo := range []string{"percentual", "regra", "fechado_em"} {
						if g[campo] != l[campo] {
							g[campo] = ""
						}
					}
					ra := num.DecOuZero(g["recebido"])
					rb := num.DecOuZero(l["recebido"])
					g["recebido"] = ra.Add(rb).StringFixed(2)
				}
				for _, campo := range []string{"base", "comissao", "pendente", "bruta"} {
					a := num.DecOuZero(agrupadas[idx][campo])
					b := num.DecOuZero(l[campo])
					agrupadas[idx][campo] = a.Add(b).StringFixed(2)
				}
			} else {
				indices[chave] = len(agrupadas)
				agrupadas = append(agrupadas, l)
			}
		}
		linhas = agrupadas
		sort.SliceStable(linhas, func(i, j int) bool {
			a, b := linhas[i][c.OrdemSQL], linhas[j][c.OrdemSQL]
			if a == b {
				a = linhas[i]["data"] + linhas[i]["numero"] + linhas[i]["produto"]
				b = linhas[j]["data"] + linhas[j]["numero"] + linhas[j]["produto"]
			}
			if c.OrdemSQL == "base" || c.OrdemSQL == "comissao" || c.OrdemSQL == "numero" || c.OrdemSQL == "pendente" || c.OrdemSQL == "recebido" || c.OrdemSQL == "percentual" || c.OrdemSQL == "bruta" {
				x := num.DecOuZero(a)
				y := num.DecOuZero(b)
				if c.Desc {
					return x.GreaterThan(y)
				}
				return x.LessThan(y)
			}
			if c.Desc {
				return a > b
			}
			return a < b
		})
		out.Total = len(linhas)
		out.Cartoes = []RelatorioCartao{{Rotulo: "Valor total", Valor: base.StringFixed(2), Tipo: "dinheiro"}, {Rotulo: "Comissão liberada", Valor: com.StringFixed(2), Tipo: "dinheiro"}}
		if c.F["comissao_percentual"] == "sim" {
			pct := "0.00"
			if !base.IsZero() {
				pct = pesoPercentual.Div(base).StringFixed(2)
			}
			cartao := RelatorioCartao{Rotulo: "Comissão integral (%)", Valor: pct + "%"}
			if c.F["comissao_valor"] == "nao" {
				out.Cartoes[1] = cartao
			} else {
				out.Cartoes = append(out.Cartoes, cartao)
			}
		}
		if c.F["exibir_comissao_bruta"] == "sim" {
			out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Comissão bruta", Valor: bruta.StringFixed(2), Tipo: "dinheiro"})
		}
		if tipo == "financeira" {
			out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Comissão pendente", Valor: pendente.StringFixed(2), Tipo: "dinheiro"})
		}
		if c.Exportar && out.Total > c.Limite {
			return out, nil
		}
		inicio := min(c.Offset, len(linhas))
		fim := min(inicio+c.Limite, len(linhas))
		out.Linhas = linhas[inicio:fim]
		return out, nil
	}
}

// filtrosComissoes preserva os filtros comuns e restringe o item ao tipo do relatório.
func filtrosComissoes(tipo string) []RelatorioFiltro {
	defs := []filtroDef{{"de", "Período de", TipoData, nil}, {"ate", "Período até", TipoData, nil}, {"vendedor_id", "Vendedor", TipoPessoa, nil},
		{"cliente_id", "Cliente", TipoTexto, nil}, {"centro_custo_id", "Centro de custo", TipoTexto, nil}}
	if tipo != "financeira" {
		defs = append(defs, filtroDef{"tipo", "Tipo", TipoEscolha, []RelatorioOpcao{{"produto", "Produtos"}, {"servico", "Serviços"}}},
			filtroDef{"entrega_de", "Prazo de entrega de", TipoData, nil}, filtroDef{"entrega_ate", "Prazo de entrega até", TipoData, nil},
			filtroDef{"comissao_percentual", "Comissão por percentual %", TipoEscolha, opcoesSimNao}, filtroDef{"comissao_valor", "Comissão por valor R$", TipoEscolha, opcoesSimNao}, filtroDef{"considerar_frete", "Considerar frete", TipoEscolha, opcoesSimNao}, filtroDef{"grupo_id", "Grupo", TipoTexto, nil}, filtroDef{"situacao_id", "Situação", TipoTexto, nil}, filtroDef{"canal_id", "Canal", TipoTexto, nil})
		campo, rotulo := "item_id", "Produto"
		if tipo == "servico" {
			campo, rotulo = "servico_id", "Serviço"
		}
		defs = append(defs, filtroDef{campo, rotulo, TipoTexto, nil})
	}
	if tipo == "financeira" {
		defs = append(defs, filtroDef{"exibir_comissao_bruta", "Exibir comissão bruta", TipoEscolha, opcoesSimNao}, filtroDef{"movimentacao", "Tipo de movimentação", TipoEscolha, opcoesMovimento}, filtroDef{"plano_conta_id", "Categoria", TipoTexto, nil}, filtroDef{"forma_id", "Forma de pagamento", TipoTexto, nil}, filtroDef{"situacao", "Situação", TipoEscolha, opcoesSituacaoFi}, filtroDef{"competencia_de", "Competência de", TipoData, nil}, filtroDef{"competencia_ate", "Competência até", TipoData, nil}, filtroDef{"valor_de", "Valor inicial", TipoTexto, nil}, filtroDef{"valor_ate", "Valor final", TipoTexto, nil}, filtroDef{"regra_liberacao", "Regra de liberação", TipoEscolha, []RelatorioOpcao{{"integral", "Integral"}, {"parcial", "Ao receber"}}}, filtroDef{"situacao_comissao", "Situação da comissão", TipoEscolha, []RelatorioOpcao{{"liberada", "Liberada"}, {"pendente", "Pendente"}}})
	}
	return filtrosDe(defs)
}

// filtrarEventosComissao seleciona as baixas elegíveis sem recalcular a comissão histórica.
func filtrarEventosComissao(ctx context.Context, tx pgx.Tx, c Consulta, tipo string) (map[string]bool, error) {
	out := map[string]bool{}
	if tipo != "financeira" {
		return nil, nil
	}
	ativo := false
	for _, campo := range []string{"forma_id", "plano_conta_id", "competencia_de", "competencia_ate", "valor_de", "valor_ate", "situacao", "movimentacao", "centro_custo_id"} {
		ativo = ativo || c.F[campo] != ""
	}
	if !ativo {
		return nil, nil
	}
	b := &db.Condicoes{}
	b.Raw("l.origem='venda' AND l.tipo='receber' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL")
	if c.F["movimentacao"] == "pagamentos" {
		b.Raw("false")
	}
	for _, campo := range []string{"forma_id", "plano_conta_id", "centro_custo_id"} {
		if v := c.F[campo]; v != "" {
			if err := confereTexto(ctx, tx, v, campo); err != nil {
				return nil, err
			}
			col := campo
			if campo == "forma_id" {
				col = "forma_pagamento_id"
			}
			if campo == "plano_conta_id" || campo == "centro_custo_id" {
				b.Add("(l."+col+"=?::uuid OR EXISTS(SELECT 1 FROM lancamento_rateios r WHERE r.lancamento_id=l.id AND r."+col+"=?::uuid))", v)
			} else {
				b.Add("l."+col+"=?::uuid", v)
			}
		}
	}
	for _, f := range []struct{ campo, op string }{{"competencia_de", ">="}, {"competencia_ate", "<="}} {
		if v := c.F[f.campo]; v != "" {
			b.Add("l.competencia"+f.op+"?::date", v)
		}
	}
	for _, f := range []struct{ campo, op string }{{"valor_de", ">="}, {"valor_ate", "<="}} {
		if v := c.F[f.campo]; v != "" {
			n, err := valorFiltro(f.campo, v)
			if err != nil {
				return nil, err
			}
			b.Add("(l.valor+l.juros-l.desconto)"+f.op+"?", n)
		}
	}
	if v := c.F["situacao"]; v != "" {
		b.Add("(CASE WHEN coalesce((SELECT sum(q.valor) FROM lancamento_baixas q WHERE q.lancamento_id=l.id AND q.estornada_em IS NULL),0)>=(l.valor+l.juros-l.desconto) THEN 'confirmado' WHEN l.vencimento<CURRENT_DATE THEN 'atrasado' ELSE 'aberto' END)=?", v)
	}
	rows, err := tx.Query(ctx, `SELECT l.origem_id,b.id FROM lancamentos l LEFT JOIN lancamento_baixas b ON b.lancamento_id=l.id AND b.estornada_em IS NULL WHERE `+strings.Join(b.Onde, " AND "), b.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pedido uuid.UUID
		var baixa *uuid.UUID
		if err := rows.Scan(&pedido, &baixa); err != nil {
			return nil, err
		}
		out[pedido.String()+"venda"] = true
		out[pedido.String()+"pendente"] = true
		if baixa != nil {
			out[pedido.String()+"0"+baixa.String()] = true
		}
	}
	return out, rows.Err()
}
