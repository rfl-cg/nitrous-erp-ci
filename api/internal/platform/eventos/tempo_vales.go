package eventos

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// VALE-03: o vale-compra com saldo que vence nos próximos DiasAvisoVale dias entra no aviso do sino «N vales vencem em até 7 dias»,
// na mesma rotina diária (sem outro agendador). A marca é por vale e validade: cada vale entra num aviso uma vez só (prorrogar muda
// a validade e o vale volta a ser candidato quando a data nova chegar perto). Um evento por lote junta os vales do dia; o
// consumidor «sino» (notificacoes) avisa quem pode prorrogar (vendas.vales.editar). O vale não tem loja: o evento vai sem loja.
const DiasAvisoVale = 7

const janelaValesTempo = `
		SELECT v.validade AS k1, v.id AS k2, NULL::uuid AS loja_id, j.chave, v.codigo, v.saldo
		FROM vales_compra v
		CROSS JOIN LATERAL (SELECT 'vale.vencendo:' || v.id || ':' || v.validade AS chave) j
		WHERE v.tenant_id = app_tenant() AND v.ativo AND v.saldo > 0
		  AND v.validade BETWEEN @dia::date AND @dia::date + @dias_vale::int`

// As marcas por vale saem no mesmo comando da marca do lote: retomar um dia ou repetir um lote não avisa de novo.
const marcasValesTempo = `, marcas_vales AS (
		INSERT INTO evento_marcas (tenant_id, chave, expira_em)
		SELECT app_tenant(), j.chave, j.k1 + 1 FROM selecionadas j
		ON CONFLICT DO NOTHING
	)`

func valesTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempoCom(ctx, tx, ValeVencendo, janelaValesTempo, "FOR SHARE OF v", `
		SELECT a.* FROM (
			SELECT 'vale.vencendo:' || @dia::date || ':' || (array_agg(j.k2 ORDER BY j.k1, j.k2))[1] AS chave,
				min(j.k1) AS k1, (array_agg(j.k2 ORDER BY j.k1, j.k2))[1] AS k2, (array_agg(j.k2 ORDER BY j.k1, j.k2))[1] AS id,
				NULL::uuid AS loja_id, @dia::date + @dias_vale::int + 1 AS expira_em, true AS avisar,
				jsonb_build_object('quantidade', count(*), 'saldo', sum(j.saldo)::text, 'primeira_validade', min(j.k1),
					'codigos', (array_agg(j.codigo ORDER BY j.k1, j.k2))[1:5], 'dias', @dias_vale::int) AS carga
			FROM selecionadas j HAVING count(*) > 0
		) a`, marcasValesTempo, pgx.NamedArgs{"dia": dia, "dias_vale": DiasAvisoVale})
}
