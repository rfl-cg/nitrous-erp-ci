package eventos

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// COM-04: a mesma rotina diária avisa as compras com a previsão de entrega vencida e mercadoria por chegar («compra.atrasada»).
// «Por chegar» é a conta única app_compra_com_saldo (a da lista a chegar). Sem outro agendador: o aviso vai só ao sino e nada
// sai ao fornecedor. A marca é por compra, previsão e semana de atraso: o primeiro aviso sai no dia seguinte à previsão e o
// lembrete se repete a cada 7 dias enquanto a compra seguir atrasada; repetir a passagem do mesmo dia não duplica. Mudar a previsão
// abre outra cadeia de avisos (a chave inclui a data). Passa de 120 dias de atraso, a compra deixa de ser candidata.
const janelaCompraAtrasadaTempo = `
		SELECT a.prevista_em AS k1, c.id AS k2, c.loja_id, j.chave,
			c.numero, c.fornecedor_id, coalesce(p.razao_social, p.nome, '') AS fornecedor, a.confirmado_em,
			@dia::date - a.prevista_em AS dias
		FROM compra_acompanhamento a
		JOIN compras c ON c.id = a.compra_id
		JOIN pessoas p ON p.id = c.fornecedor_id
		CROSS JOIN LATERAL (SELECT 'compra.atrasada:' || c.id || ':' || a.prevista_em || ':' || ((@dia::date - a.prevista_em - 1) / 7) AS chave) j
		WHERE a.tenant_id = app_tenant() AND c.deleted_at IS NULL
		  AND a.prevista_em BETWEEN @dia::date - 120 AND @dia::date - 1
		  AND app_compra_com_saldo(c.id)`

func comprasAtrasadasTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, CompraAtrasada, janelaCompraAtrasadaTempo, "FOR SHARE OF a", `
		SELECT j.*, j.k2 AS id, j.k1 + 1 + ((j.dias - 1) / 7 + 1) * 7 AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'numero', j.numero, 'loja_id', j.loja_id, 'fornecedor_id', j.fornecedor_id,
				'fornecedor_nome', j.fornecedor, 'prevista_em', j.k1, 'dias', j.dias, 'confirmado', j.confirmado_em IS NOT NULL) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia})
}
