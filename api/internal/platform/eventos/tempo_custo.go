package eventos

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/estoque/custosql"
)

// NOT-03: a mesma rotina diária avisa, uma vez por loja e dia, que compras recebidas no dia anterior trouxeram o custo acima do
// custo registrado da loja («custo.subiu»). É a regra do relatório «Custo que subiu» (alta mínima padrão em custosql.AltaPadraoPct),
// só que olhada na hora da compra: o custo de referência é o que valia ANTES da entrada, lido do razão custo_historico quando a
// regra «Valor de custo nas compras» atualiza o custo (último ou médio) e, sem linha no razão (não atualizar), do custo da loja
// ou do cadastro. Compra excluída ou estornada não conta. O evento traz só números e o maior aumento (nome do produto, sem custo
// em R$); quem recebe o aviso é quem tem relatorios.custos.ver e acesso à loja. A marca é por loja e dia: repetir a passagem
// não duplica.
const janelaCustoSubiuTempo = `
		SELECT (@dia::date - 1) AS k1, lj.id AS k2, lj.id AS loja_id, j.chave, a.n, a.item_id, a.produto, a.alta
		FROM lojas lj
		CROSS JOIN LATERAL (
			SELECT count(*) OVER ()::int AS n, x.item_id, x.produto, x.alta
			FROM (
				SELECT DISTINCT ON (m.item_id) m.item_id, i.nome AS produto, (m.custo_unit - r.custo) / r.custo * 100 AS alta
				FROM estoque_movimentos m
				JOIN compras cp ON cp.id = m.origem_id AND cp.deleted_at IS NULL
				JOIN itens i ON i.id = m.item_id AND i.deleted_at IS NULL
				LEFT JOIN item_lojas il ON il.item_id = m.item_id AND il.loja_id = m.loja_id
				CROSS JOIN LATERAL (SELECT coalesce(
					(SELECT h.custo_antes FROM custo_historico h WHERE h.origem = 'compra' AND h.origem_id = m.origem_id
						AND h.item_id = m.item_id AND h.loja_id = m.loja_id ORDER BY h.created_at, h.id LIMIT 1),
					il.custo_medio, ` + custosql.Cadastro + `) AS custo) r
				WHERE m.tenant_id = app_tenant() AND m.loja_id = lj.id AND m.origem = 'compra' AND m.tipo = 'entrada' AND m.custo_unit > 0
				  AND (m.created_at AT TIME ZONE 'America/Sao_Paulo')::date = @dia::date - 1
				  AND NOT EXISTS (SELECT 1 FROM estoque_movimentos e WHERE e.origem = 'estorno_compra' AND e.origem_id = m.origem_id
					AND e.item_id = m.item_id AND e.loja_id = m.loja_id AND (e.created_at, e.id) > (m.created_at, m.id))
				  AND r.custo > 0 AND (m.custo_unit - r.custo) / r.custo * 100 >= @alta::numeric
				ORDER BY m.item_id, alta DESC
			) x
			ORDER BY x.alta DESC LIMIT 1
		) a
		CROSS JOIN LATERAL (SELECT 'custo.subiu:' || lj.id || ':' || (@dia::date - 1) AS chave) j
		WHERE lj.tenant_id = app_tenant() AND lj.ativo`

func custoSubiuTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, CustoSubiu, janelaCustoSubiuTempo, "FOR SHARE OF lj", `
		SELECT j.*, j.k2 AS id, j.k1 + 30 AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'loja_id', j.loja_id, 'dia', j.k1, 'produtos', j.n, 'item_id', j.item_id,
				'produto', j.produto, 'alta_pct', round(j.alta, 1)::text) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia, "alta": custosql.AltaPadraoPct})
}
