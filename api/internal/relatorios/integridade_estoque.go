package relatorios

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/db"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/apperr"
)

// OE-08: diagnóstico de integridade do estoque (só leitura). Para cada produto e loja compara o saldo do cadastro (item_lojas.atual)
// com o último saldo_apos e com a soma dos movimentos, confere a cadeia dos saldos (cada movimento parte do saldo do anterior), o saldo
// negativo quando a empresa o proíbe e o saldo sem movimento (ou movimento sem saldo no cadastro). Só aparece o que está errado.
// Toda mudança de saldo passa por movimento.Aplicar; uma diferença aqui aponta alteração fora dele (ou defeito a corrigir).
// EST-03: confere também a soma dos lotes com o saldo da loja, o custo médio zero ou negativo com saldo e o movimento cujo documento de
// origem não existe mais, e sugere o ajuste (soma dos movimentos − saldo gravado). O ajuste sai pelo formulário de ajuste de estoque
// (movimento.Aplicar) com o campo explícito correcao_integridade; os movimentos marcados não entram na soma, senão a diferença nunca
// fecharia (o ajuste muda o saldo e a soma no mesmo valor), nem na cadeia (o marcado parte do saldo gravado, não do razão: é o salto que
// corrige). O texto da observação não conta: qualquer um poderia digitá-lo.
func integridadeEstoque() *Def {
	return &Def{Perms: []string{"relatorios.estoque.ver", "itens.produtos.ver"}, AceitaLoja: true, Run: rodarIntegridadeEstoque, ColunaProduto: "produto", ChaveProduto: "item_id",
		Info: RelatorioInfo{ID: "integridade-estoque", Grupo: GrupoEstoque, Titulo: "Integridade do estoque", Descricao: "Diagnóstico: compara o saldo de cada produto e loja com o último saldo e com a soma dos movimentos, e identifica cadeias interrompidas, saldo negativo proibido, saldo sem movimento, soma dos lotes diferente do saldo, custo médio zero ou negativo e movimento sem o documento de origem. Somente leitura: o ajuste sugerido abre o formulário de ajuste de estoque. Atenção: \"saldo no cadastro sem movimento\" (e produto que passou a controlar lote com saldo antigo) também aparece em estoque legado ou importado, que foi criado sem movimento ou sem lote.",
			OrdemPadrao: "produto", AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{{"item_id", "Produto", TipoTexto, nil}}),
			Colunas: colunasDe([]colunaDef{
				{"codigo", "Cód. interno", TipoTexto, "codigo", true, false}, {"produto", "Produto", TipoTexto, "lower(produto)", true, false}, {"loja", "Loja", TipoTexto, "loja", true, false},
				{"saldo_cadastro", "Saldo no cadastro", TipoNumero, "saldo_cadastro", true, false}, {"ultimo_saldo", "Último saldo", TipoNumero, "ultimo_saldo", true, false},
				{"soma_movimentos", "Soma dos movimentos", TipoNumero, "soma_movimentos", true, false}, {"diferenca", "Diferença", TipoNumero, "diferenca", true, false},
				{"quebras", "Cadeias quebradas", TipoNumero, "quebras", true, false}, {"problema", "Problema", TipoTexto, "problema", true, false},
				{"ajuste", "Ajuste sugerido", TipoNumero, "ajuste", true, false}, {"soma_lotes", "Soma dos lotes", TipoNumero, "soma_lotes", false, false},
				{"item_id", "Id do produto", TipoTexto, "", false, false}, {"loja_id", "Id da loja", TipoTexto, "", false, false},
			})}}
}

func rodarIntegridadeEstoque(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	b := &db.Condicoes{}
	var pLoja, pItem string // o $n dos filtros de loja e produto ("" = sem filtro); o mesmo filtro vale nos movimentos (índice tenant, item, data) e nos lotes
	if c.LojasFiltrar {
		pLoja = b.Param(c.Lojas)
		b.Raw("r.loja_id = ANY(" + pLoja + "::uuid[])")
	}
	if v := c.F["item_id"]; v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return out, apperr.InvalidMsg("Identificador inválido.")
		}
		if err := confere(ctx, tx, id, "item_id"); err != nil {
			return out, err
		}
		pItem = b.Param(v)
		b.Raw("r.item_id = " + pItem)
	}
	onde := ""
	if len(b.Onde) > 0 {
		onde = " AND " + joinE(b.Onde)
	}
	ondeMv := filtroLojaItem("m.loja_id", "m.item_id", pLoja, pItem)
	ondeLt := filtroLojaItem("ll.loja_id", "l.item_id", pLoja, pItem)
	custoMedio := "false" // o custo só aparece para quem vê custos (S-08)
	if c.VerCustos {
		custoMedio = "(r.custo_medio IS NOT NULL AND r.custo_medio <= 0 AND r.atual > 0)"
	}
	base := `WITH mv AS (
		SELECT item_id, loja_id, count(*) n, coalesce(sum(delta) FILTER (WHERE NOT corrige), 0) soma, (array_agg(saldo_apos ORDER BY created_at DESC, id DESC))[1] ultimo,
			count(*) FILTER (WHERE ant IS NOT NULL AND NOT corrige AND saldo_apos <> ant + delta) quebras, count(*) FILTER (WHERE sem_origem) orfaos
		FROM (SELECT m.item_id, m.loja_id, m.saldo_apos, m.created_at, m.id, ` + movimento.DeltaSQL + ` delta,
				` + movimento.CorrigeSQL + ` corrige,
				(m.origem_id IS NOT NULL AND NOT CASE
					WHEN m.origem IN ('ajuste', 'zerar', 'perda') THEN EXISTS (SELECT 1 FROM estoque_ajustes x WHERE x.id = m.origem_id)
					WHEN m.origem IN ('compra', 'estorno_compra') THEN EXISTS (SELECT 1 FROM compras x WHERE x.id = m.origem_id)
					WHEN m.origem IN ('venda', 'estorno_venda') THEN EXISTS (SELECT 1 FROM pedidos x WHERE x.id = m.origem_id)
					WHEN m.origem = 'devolucao' THEN EXISTS (SELECT 1 FROM devolucoes x WHERE x.id = m.origem_id)
					WHEN m.origem = 'devolucao_compra' THEN EXISTS (SELECT 1 FROM devolucoes_compra x WHERE x.id = m.origem_id)
					WHEN m.origem = 'transferencia' THEN EXISTS (SELECT 1 FROM transferencias x WHERE x.id = m.origem_id)
					WHEN m.origem IN ('contagem', 'estorno_contagem') THEN EXISTS (SELECT 1 FROM contagens x WHERE x.id = m.origem_id)
					ELSE true END) sem_origem,
				lag(m.saldo_apos) OVER (PARTITION BY m.item_id, m.loja_id ORDER BY m.created_at, m.id) ant
			FROM estoque_movimentos m` + ondeMv + `) x GROUP BY item_id, loja_id),
	lt AS (SELECT l.item_id, ll.loja_id, sum(ll.atual) soma FROM item_lote_lojas ll JOIN item_lotes l ON l.id = ll.lote_id` + ondeLt + ` GROUP BY l.item_id, ll.loja_id),
	neg AS (SELECT coalesce((SELECT (config->>'estoque_negativo')::boolean FROM estoque_config LIMIT 1), true) permite),
	r AS (SELECT coalesce(il.item_id, mv.item_id) item_id, coalesce(il.loja_id, mv.loja_id) loja_id, il.atual, il.custo_medio, mv.n, mv.soma, mv.ultimo, coalesce(mv.quebras, 0) quebras, coalesce(mv.orfaos, 0) orfaos
		FROM item_lojas il FULL JOIN mv ON mv.item_id = il.item_id AND mv.loja_id = il.loja_id),
	p AS (SELECT i.codigo, i.nome produto, l.nome loja, r.item_id, app_casas(coalesce(r.atual, 0),3) saldo_cadastro, app_casas(r.ultimo,3) ultimo_saldo, app_casas(coalesce(r.soma, 0),3) soma_movimentos,
			app_casas(coalesce(r.atual, 0) - coalesce(r.soma, 0),3) diferenca, r.quebras, r.loja_id,
			CASE WHEN r.n IS NOT NULL AND r.atual IS NOT NULL AND r.atual <> r.soma THEN app_casas(r.soma - r.atual,3) END ajuste,
			CASE WHEN i.controla_lote THEN app_casas(coalesce(lt.soma, 0),3) END soma_lotes,
			concat_ws('; ',
				CASE WHEN r.atual IS NULL THEN 'Há movimentos, mas a loja não tem saldo no cadastro do produto' END,
				CASE WHEN r.n IS NULL AND r.atual <> 0 THEN 'Saldo no cadastro sem nenhum movimento' END,
				CASE WHEN r.n IS NOT NULL AND r.atual IS NOT NULL AND r.atual <> r.ultimo THEN 'Saldo do cadastro diferente do último movimento' END,
				CASE WHEN r.n IS NOT NULL AND r.atual IS NOT NULL AND r.atual <> r.soma THEN 'Saldo do cadastro diferente da soma dos movimentos' END,
				CASE WHEN r.quebras > 0 THEN 'Cadeia de saldos quebrada em ' || r.quebras || CASE WHEN r.quebras = 1 THEN ' movimento' ELSE ' movimentos' END END,
				CASE WHEN r.atual < 0 AND NOT (SELECT permite FROM neg) THEN 'Saldo negativo com o estoque negativo desativado' END,
				CASE WHEN i.controla_lote AND coalesce(lt.soma, 0) <> coalesce(r.atual, 0) THEN 'Soma dos lotes diferente do saldo da loja' END,
				CASE WHEN ` + custoMedio + ` THEN 'Custo médio zero ou negativo com saldo' END,
				CASE WHEN r.orfaos > 0 THEN r.orfaos || CASE WHEN r.orfaos = 1 THEN ' movimento' ELSE ' movimentos' END || ' sem o documento de origem' END) problema
		FROM r JOIN itens i ON i.id = r.item_id AND i.tipo = 'produto' AND i.deleted_at IS NULL AND i.movimenta_estoque
		JOIN lojas l ON l.id = r.loja_id LEFT JOIN lt ON lt.item_id = r.item_id AND lt.loja_id = r.loja_id WHERE true` + onde + `),
	d AS (SELECT * FROM p WHERE problema <> '') `
	// Uma só leitura: o total e as cadeias quebradas vêm de funções de janela sobre o mesmo CTE (sem rodá-lo de novo só para contar).
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	linhas, err := jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(d)::jsonb || jsonb_build_object('_total', count(*) OVER (), '_quebradas', count(*) FILTER (WHERE quebras > 0) OVER ()) FROM d ORDER BY %s %s,item_id,loja%s", c.OrdemSQL, c.Direcao(), c.SQLJanela()), b.Args)
	if err != nil {
		return out, err
	}
	var quebradas int
	if len(linhas) > 0 {
		out.Total, _ = strconv.Atoi(linhas[0]["_total"])
		quebradas, _ = strconv.Atoi(linhas[0]["_quebradas"])
	} else if c.Offset > 0 { // página além do fim: sem linhas não há janela; conta à parte (caso raro)
		if err := tx.QueryRow(ctx, base+"SELECT count(*)::int, count(*) FILTER (WHERE quebras > 0)::int FROM d", b.Args...).Scan(&out.Total, &quebradas); err != nil {
			return out, err
		}
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	for _, l := range linhas {
		delete(l, "_total")
		delete(l, "_quebradas")
	}
	out.Linhas = linhas
	out.Cartoes = []RelatorioCartao{{Rotulo: "Com divergência", Valor: fmt.Sprint(out.Total), Tipo: "numero", Detalhe: "produto e loja"}, {Rotulo: "Cadeias quebradas", Valor: fmt.Sprint(quebradas), Tipo: "numero"}}
	return out, nil
}

// filtroLojaItem monta o WHERE de loja e produto sobre as colunas dadas (pLoja e pItem são os $n dos argumentos; "" = sem filtro).
func filtroLojaItem(colLoja, colItem, pLoja, pItem string) string {
	var w []string
	if pLoja != "" {
		w = append(w, colLoja+" = ANY("+pLoja+"::uuid[])")
	}
	if pItem != "" {
		w = append(w, colItem+" = "+pItem)
	}
	if len(w) == 0 {
		return ""
	}
	return " WHERE " + joinE(w)
}
