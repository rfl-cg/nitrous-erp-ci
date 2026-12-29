package marketing

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/vendas"
)

// Os parâmetros comuns são período, lojas, restrição, busca e produto.
const vendasROISQL = ` FROM pedidos p JOIN situacoes_pedido s ON s.id=p.situacao_venda_id AND s.lanca_financeiro
	WHERE p.deleted_at IS NULL AND (NOT $4 OR p.loja_id=ANY($3)) AND ` + vendas.CondicaoEtapaVendaSQL

const campanhasROISQL = `WITH vendas_periodo AS (
	SELECT p.id,coalesce(p.campanha_roi_id,c.id) campanha_id,
	  p.total-p.frete-coalesce(d.valor,0) receita,
	  coalesce(x.custo,0)-coalesce(d.custo,0) custo
	FROM pedidos p JOIN situacoes_pedido s ON s.id=p.situacao_venda_id AND s.lanca_financeiro
	LEFT JOIN LATERAL ` + ultimoCliqueCampanhaSQL + ` ON p.campanha_roi_id IS NULL
	LEFT JOIN roi_campanhas c ON c.email_campanha_id=origem.campanha_id
	LEFT JOIN LATERAL (SELECT sum(i.quantidade*i.custo_unit) custo FROM pedido_itens i WHERE i.pedido_id=p.id) x ON true
	LEFT JOIN LATERAL (
	  SELECT sum(di.valor) valor,sum(di.quantidade*pi.custo_unit) custo
	  FROM devolucoes dv JOIN devolucao_itens di ON di.devolucao_id=dv.id
	  JOIN pedido_itens pi ON pi.pedido_id=p.id AND pi.ordem=di.pedido_ordem
	  WHERE dv.pedido_id=p.id
	) d ON true
	WHERE p.deleted_at IS NULL AND p.data_venda BETWEEN $1 AND $2 AND (NOT $4 OR p.loja_id=ANY($3))
 AND ($7::uuid IS NULL OR p.vendedor_id=$7)
	  AND ` + vendas.CondicaoEtapaVendaSQL + `
	  AND ($6::uuid IS NULL OR EXISTS(SELECT 1 FROM pedido_itens i WHERE i.pedido_id=p.id AND i.item_id=$6))
), vendas_atribuidas AS (
	SELECT campanha_id,count(*) vendas,sum(receita) receita,sum(receita-custo) lucro
	FROM vendas_periodo WHERE campanha_id IS NOT NULL GROUP BY campanha_id
), custos AS (
	SELECT x.campanha_id,sum(coalesce(x.valor,CASE WHEN NOT $4 OR l.loja_id=ANY($3) THEN l.valor END,0)) custo,
	  coalesce(bool_or(x.valor IS NULL AND l.id IS NOT NULL AND $4 AND NOT l.loja_id=ANY($3)),false) parcial
	FROM roi_campanha_custos x LEFT JOIN lancamentos l ON l.id=x.lancamento_id AND l.deleted_at IS NULL
	   AND l.cancelado_em IS NULL
	WHERE x.data BETWEEN $1 AND $2 GROUP BY x.campanha_id
), resultado AS (
	SELECT c.id,c.nome,coalesce(v.receita,0) receita,coalesce(v.lucro,0) lucro,coalesce(k.custo,0) custo,
	       0::numeric anterior,coalesce(v.vendas,0) vendas,0 dias,coalesce(k.parcial,false) parcial
	FROM roi_campanhas c LEFT JOIN vendas_atribuidas v ON v.campanha_id=c.id LEFT JOIN custos k ON k.campanha_id=c.id
	WHERE (c.inicio<=$2 AND c.fim>=$1 OR v.campanha_id IS NOT NULL OR k.campanha_id IS NOT NULL)
	  AND ($5='' OR strpos(lower(c.nome),lower($5))>0)
) `

// O preço e o custo são os gravados na venda. O desconto global é repartido entre linhas pelo subtotal.
const promocoesROISQL = `WITH vendas AS (
	SELECT p.id,p.data_venda,p.total-p.frete valor` + vendasROISQL + `
	AND p.data_venda BETWEEN ($1::date-($2::date-$1::date+1)) AND $2
), linhas AS (
	SELECT p.data_venda,i.item_id,
	  i.subtotal*coalesce(p.valor/nullif(x.subtotal,0),1) - coalesce(d.valor,0) receita,
	  (i.quantidade-coalesce(d.quantidade,0))*i.custo_unit cmv,
	  greatest(0,i.valor_unit-i.subtotal*coalesce(p.valor/nullif(x.subtotal,0),1)/i.quantidade)
	     * greatest(0,i.quantidade-coalesce(d.quantidade,0)) desconto
	FROM vendas p JOIN pedido_itens i ON i.pedido_id=p.id AND i.tipo='produto'
	CROSS JOIN LATERAL (SELECT sum(subtotal) subtotal FROM pedido_itens WHERE pedido_id=p.id) x
	LEFT JOIN LATERAL (
	  SELECT sum(di.quantidade) quantidade,sum(di.valor) valor
	  FROM devolucoes dv JOIN devolucao_itens di ON di.devolucao_id=dv.id
	  WHERE dv.pedido_id=p.id AND di.pedido_ordem=i.ordem
	) d ON true
	WHERE ($6::uuid IS NULL OR i.item_id=$6)
), totais AS (
	SELECT item_id,sum(receita) FILTER (WHERE data_venda >= $1) receita,
	  sum(receita-cmv) FILTER (WHERE data_venda >= $1) lucro,
	  sum(receita-cmv) FILTER (WHERE data_venda < $1) anterior,
	  sum(desconto) FILTER (WHERE data_venda >= $1) custo
	FROM linhas GROUP BY item_id
), resultado AS (
	SELECT i.id,i.nome,t.receita,t.lucro,t.custo,coalesce(t.anterior,0) anterior,0 vendas,0 dias,false parcial
	FROM totais t JOIN itens i ON i.id=t.item_id
	WHERE t.custo>0 AND ($5='' OR strpos(lower(i.nome),lower($5))>0)
) `

// FIFO atribui as unidades vendidas a entradas reais por produto e loja. O CMV permanece
// o custo médio unitário que Vendas gravou. A receita é ponderada pela fração da baixa.
const comprasROISQL = `WITH compras_periodo AS (
	SELECT c.id,c.loja_id,c.data_emissao,c.numero,
	  greatest(0,coalesce(sum(b.valor+b.juros+b.multa+b.tarifa-b.desconto),0)-coalesce(max(dv.valor),0)) pago
	FROM compras c LEFT JOIN LATERAL (
	  SELECT sum(d.a_receber) valor FROM devolucoes_compra d WHERE d.compra_id=c.id AND d.created_at < (($2::date+1)::timestamp AT TIME ZONE 'America/Sao_Paulo')
	) dv ON true
	LEFT JOIN lancamentos l ON l.origem='compra' AND l.origem_id=c.id AND l.loja_id=c.loja_id
	  AND l.tipo='pagar' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
	LEFT JOIN lancamento_baixas b ON b.lancamento_id=l.id AND b.data <= $2 AND b.estornada_em IS NULL
	WHERE c.tipo='produto' AND c.estoque_lancado AND c.deleted_at IS NULL AND c.data_emissao BETWEEN $1 AND $2
	   AND (NOT $4 OR c.loja_id=ANY($3)) AND ($5='' OR strpos(c.numero::text,$5)>0)
	   AND ($6::uuid IS NULL OR EXISTS(SELECT 1 FROM compra_itens i WHERE i.compra_id=c.id AND i.item_id=$6))
	GROUP BY c.id
), produtos AS (
	SELECT DISTINCT i.item_id,c.loja_id FROM compras_periodo c JOIN compra_itens i ON i.compra_id=c.id
), movimentos AS (
	SELECT m.*,
	   sum(CASE WHEN m.tipo='entrada' THEN m.quantidade ELSE 0 END) OVER w entradas,
	   sum(CASE WHEN m.tipo='saida' THEN m.quantidade ELSE 0 END) OVER w saidas
	FROM estoque_movimentos m JOIN produtos pr ON pr.item_id=m.item_id AND pr.loja_id=m.loja_id
	WHERE m.created_at < (($2::date+1)::timestamp AT TIME ZONE 'America/Sao_Paulo')
	   AND m.origem NOT IN ('estorno_compra','estorno_venda')
	   AND NOT EXISTS (
	     SELECT 1 FROM estoque_movimentos est
	     WHERE m.origem IN ('compra','venda') AND est.origem='estorno_'||m.origem
	       AND est.origem_id=m.origem_id AND est.loja_id=m.loja_id AND est.item_id=m.item_id
	       AND (est.created_at,est.id)>(m.created_at,m.id)
	       AND est.created_at < (($2::date+1)::timestamp AT TIME ZONE 'America/Sao_Paulo')
	   )
	WINDOW w AS (PARTITION BY m.loja_id,m.item_id ORDER BY m.created_at,m.id ROWS UNBOUNDED PRECEDING)
), vendas_itens AS (
	SELECT p.id,p.loja_id,i.item_id,
	   sum(i.quantidade-coalesce(d.quantidade,0)) quantidade,
	   sum(i.subtotal*coalesce((p.total-p.frete)/nullif(p.total_produtos+p.total_servicos,0),1)-coalesce(d.valor,0)) receita,
	   sum((i.quantidade-coalesce(d.quantidade,0))*i.custo_unit) cmv
	FROM pedidos p JOIN situacoes_pedido s ON s.id=p.situacao_venda_id AND s.lanca_financeiro
	JOIN pedido_itens i ON i.pedido_id=p.id AND i.tipo='produto'
	JOIN produtos pr ON pr.item_id=i.item_id AND pr.loja_id=p.loja_id
	LEFT JOIN LATERAL (
	  SELECT sum(di.quantidade) quantidade,sum(di.valor) valor
	  FROM devolucoes dv JOIN devolucao_itens di ON di.devolucao_id=dv.id
	  WHERE dv.pedido_id=p.id AND di.pedido_ordem=i.ordem
	) d ON true
	WHERE p.deleted_at IS NULL AND p.data_venda <= $2 AND ` + vendas.CondicaoEtapaVendaSQL + `
	GROUP BY p.id,p.loja_id,i.item_id
), atribuicoes AS (
	SELECT e.origem_id compra_id,v.receita*frac.fator receita,(v.receita-v.cmv)*frac.fator lucro
	FROM movimentos e JOIN compras_periodo c ON c.id=e.origem_id AND c.loja_id=e.loja_id
	JOIN movimentos s ON s.loja_id=e.loja_id AND s.item_id=e.item_id AND s.origem='venda' AND s.tipo='saida'
	  AND (s.created_at,s.id)>(e.created_at,e.id) AND s.saidas>e.entradas-e.quantidade AND s.saidas-s.quantidade<e.entradas
	JOIN vendas_itens v ON v.id=s.origem_id AND v.loja_id=s.loja_id AND v.item_id=s.item_id
	CROSS JOIN LATERAL (
	  SELECT greatest(0,least(e.entradas,s.saidas)-greatest(e.entradas-e.quantidade,s.saidas-s.quantidade))
	    / nullif(s.quantidade,0) fator
	) frac
	WHERE e.origem='compra' AND e.tipo='entrada'
), totais AS (
	SELECT compra_id,sum(receita) receita,sum(lucro) lucro FROM atribuicoes GROUP BY compra_id
), resultado AS (
	SELECT c.id,'Compra nº '||c.numero nome,coalesce(t.receita,0) receita,coalesce(t.lucro,0) lucro,
	  c.pago custo,0::numeric anterior,0 vendas,($2::date-c.data_emissao+1) dias,false parcial
	FROM compras_periodo c LEFT JOIN totais t ON t.compra_id=c.id
) `

func consultarROI(ctx context.Context, tx pgx.Tx, f FiltroRelatorioROI, de, ate time.Time, item *uuid.UUID, lojas []uuid.UUID, restrito bool, jan db.Janela) ([]LinhaRelatorioROI, int, error) {
	consulta := map[string]string{"campanhas": campanhasROISQL, "promocoes": promocoesROISQL, "compras": comprasROISQL}[f.Tipo]
	coluna := map[string]string{"receita": "receita", "lucro": "lucro", "investimento": "custo"}[f.Sort]
	if coluna == "" {
		coluna = "nome"
	}
	ordem := " " + db.DirecaoDe(f.Order)
	args := []any{de, ate, lojas, restrito, f.Q, item}
	if f.Tipo == "campanhas" {
		args = append(args, nil)
	}
	var total int
	if err := tx.QueryRow(ctx, consulta+"SELECT count(*) FROM resultado", args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limite, argsJ := jan.SQLParam(len(args) + 1)
	rows, err := tx.Query(ctx, consulta+`SELECT id,nome,receita,lucro,custo,anterior,vendas,dias,parcial FROM resultado ORDER BY `+
		coluna+ordem+",id"+limite, append(args, argsJ...)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []LinhaRelatorioROI{}
	for rows.Next() {
		var t totaisROI
		if err := rows.Scan(&t.id, &t.nome, &t.receita, &t.lucro, &t.custo, &t.lucroAnterior, &t.vendas, &t.dias, &t.parcial); err != nil {
			return nil, 0, err
		}
		out = append(out, linhaROI(f.Tipo, t))
	}
	return out, total, rows.Err()
}
