package seguranca

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PERM-41 (permissoes-v2.md §21 e §23.13): as duas anomalias de IA, nas regras do PERM-28 (mesma rotina, mesma configuração, mesmo alerta).
// Nenhuma lê conversa: só o razão de gasto (ia_gastos) e a trilha de recusas (acesso_log, só códigos).

// IAGastoPico: gasto de IA da pessoa no dia > max(piso, 5 × p95 dos 30 dias anteriores dela; dia sem gasto conta zero). Só conta o gasto liquidado.
func regraIAGastoPico(ctx context.Context, tx pgx.Tx, lim LimitesAnomalia) ([]AchadoAnomalia, error) {
	rows, err := tx.Query(ctx, `WITH hoje AS (SELECT (now() AT TIME ZONE 'America/Sao_Paulo')::date d),
		por_dia AS (SELECT usuario_id, dia, sum(custo_microusd)::numeric q FROM ia_gastos
			WHERE estado = 'liquidado' AND usuario_id IS NOT NULL AND dia >= (SELECT d FROM hoje) - 30 GROUP BY 1, 2)
		SELECT h.usuario_id, h.q::bigint, coalesce(b.p95, 0)::bigint, (SELECT d FROM hoje)
		FROM por_dia h LEFT JOIN (SELECT u.usuario_id, percentile_cont(0.95) WITHIN GROUP (ORDER BY coalesce(p.q, 0)) p95
			FROM (SELECT DISTINCT usuario_id FROM por_dia) u
			CROSS JOIN generate_series(1, 30) AS atras
			LEFT JOIN por_dia p ON p.usuario_id = u.usuario_id AND p.dia = (SELECT d FROM hoje) - atras
			GROUP BY 1) b ON b.usuario_id = h.usuario_id
		WHERE h.dia = (SELECT d FROM hoje) AND h.q > greatest($1::numeric, 5 * coalesce(b.p95, 0))
		AND EXISTS (SELECT 1 FROM users u WHERE u.id = h.usuario_id)`, lim.IAGastoMinimo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AchadoAnomalia
	for rows.Next() {
		var u uuid.UUID
		var q, p95 int64
		var dia any
		if err := rows.Scan(&u, &q, &p95, &dia); err != nil {
			return nil, err
		}
		out = append(out, AchadoAnomalia{UsuarioID: u, Chave: fmt.Sprintf("iag:%s:%v", u, dia),
			Texto:   fmt.Sprintf("%%s consumiu US$ %.2f em IA hoje; o consumo habitual (p95 dos últimos 30 dias) é US$ %.2f e o mínimo para alerta é US$ %.2f.", float64(q)/1e6, float64(p95)/1e6, float64(lim.IAGastoMinimo)/1e6),
			Detalhe: map[string]any{"gasto_microusd": q, "p95_microusd": p95}})
	}
	return out, rows.Err()
}

// IASondagem: mais de N ferramentas de IA recusadas por estarem fora do perfil em 30 minutos (a rotina roda a cada 15: olha as recusas
// da rodada e os 30 minutos anteriores a cada uma). Entram só os eventos «negado» do domínio ia.<ferramenta> com o motivo do perfil.
func regraIASondagem(ctx context.Context, tx pgx.Tx, lim LimitesAnomalia) ([]AchadoAnomalia, error) {
	rows, err := tx.Query(ctx, `WITH janelas AS (
		SELECT usuario_id, criado_em, seq, count(*) OVER (PARTITION BY usuario_id ORDER BY criado_em
			RANGE BETWEEN interval '30 minutes' PRECEDING AND CURRENT ROW) AS recusas
		FROM acesso_log WHERE evento = 'negado' AND dominio LIKE 'ia.%' AND motivo = 'ia_ferramenta_fora_do_perfil'
			AND usuario_id IS NOT NULL AND criado_em > now() - interval '45 minutes')
		SELECT usuario_id, max(recusas), min(seq) FROM janelas
		WHERE criado_em > now() - interval '15 minutes' AND recusas > $1 GROUP BY usuario_id`, lim.IASondagem)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AchadoAnomalia
	for rows.Next() {
		var u uuid.UUID
		var n int
		var janela int64
		if err := rows.Scan(&u, &n, &janela); err != nil {
			return nil, err
		}
		out = append(out, AchadoAnomalia{UsuarioID: u, Chave: fmt.Sprintf("ias:%s:%d", u, janela),
			Texto:   fmt.Sprintf("%%s teve %d ferramentas de IA recusadas por estarem fora do perfil em 30 minutos (limite %d).", n, lim.IASondagem),
			Detalhe: map[string]any{"recusas": n}})
	}
	return out, rows.Err()
}
