package eventos

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/retomada"
)

// ORC-02: o orçamento aberto parado há N dias ou perto da validade publica «orcamento.parado» uma vez por orçamento e episódio (a
// marca leva o dia da última mudança do orçamento: se ele for mexido e parar de novo, avisa de novo). A regra e a configuração
// (ligado, dias, antecedência) são do pacote retomada, as mesmas da Agenda. O sino avisa só o vendedor; nada vai ao cliente.
func janelaRetomadaTempo() string {
	return `
		SELECT (p.updated_at AT TIME ZONE 'America/Sao_Paulo')::date AS k1, p.id AS k2, p.loja_id, j.chave, p.numero_orcamento, p.cliente_id, p.total, rg.motivo,
			p.validade_ate, ` + retomada.Vendedor + ` AS vendedor_user_id, ` + retomada.UltimoDiaAviso() + ` AS ultimo_dia,
			(p.updated_at AT TIME ZONE 'America/Sao_Paulo')::date AS parado_desde
		FROM pedidos p ` + retomada.Juncoes("@dia::date") + `
		CROSS JOIN LATERAL (SELECT 'orcamento.parado:' || p.id || ':' || rg.motivo || ':' ||
			CASE rg.motivo WHEN '` + retomada.Vencendo + `' THEN p.validade_ate::text ELSE (p.updated_at AT TIME ZONE 'America/Sao_Paulo')::date::text END AS chave) j
		WHERE p.tenant_id = app_tenant() AND ` + retomada.Onde + `
		  AND @dia::date <= ` + retomada.UltimoDiaAviso()
}

func retomadaTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, OrcamentoParado, janelaRetomadaTempo(), "FOR SHARE OF p", `
		SELECT j.*, j.k2 AS id, j.ultimo_dia AS expira_em, j.vendedor_user_id IS NOT NULL AS avisar,
			jsonb_build_object('id', j.k2, 'loja_id', j.loja_id, 'numero', j.numero_orcamento, 'cliente_id', j.cliente_id,
				'total', j.total::text, 'motivo', j.motivo, 'validade', j.validade_ate, 'vendedor_user_id', j.vendedor_user_id,
				'dias', CASE j.motivo WHEN '`+retomada.Vencendo+`' THEN j.validade_ate - @dia::date ELSE @dia::date - j.parado_desde END) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia})
}
