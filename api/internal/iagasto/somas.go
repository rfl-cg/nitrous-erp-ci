package iagasto

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Os tetos conferidos pela reserva; são as dimensões de ia_gastos_totais (migration 1820).
const (
	dimEmpresa = "empresa"
	dimOrigem  = "origem"
	dimUsuario = "usuario"
	dimGrupo   = "grupo"
)

// gasto é a ÚNICA soma dos tetos: o liquidado (ia_gastos_totais, mantida por gatilho) mais as reservas ainda correndo (uma reserva
// esquecida por uma queda expira em 10 minutos), no dia e no mês dele. Tem de ser UMA instrução só: a liquidação não passa pela trava
// da reserva, e duas leituras separadas poderiam não ver o valor em nenhum dos lados. `chave`: "" (empresa), origem, pessoa ou grupo.
func gasto(ctx context.Context, tx pgx.Tx, dimensao, chave, dia string) (noDia, noMes int64, err error) {
	filtro := ""
	switch dimensao {
	case dimOrigem:
		filtro = " AND origem = $3"
	case dimUsuario:
		filtro = " AND usuario_id::text = $3"
	case dimGrupo:
		filtro = " AND grupos::text[] @> ARRAY[$3::text]"
	default:
		filtro = " AND $3 = ''"
	}
	const mes = `dia >= date_trunc('month', $1::date)::date AND dia < (date_trunc('month', $1::date) + interval '1 month')::date`
	err = tx.QueryRow(ctx, `SELECT coalesce(sum(custo_microusd) FILTER (WHERE dia = $1::date), 0)::bigint, coalesce(sum(custo_microusd), 0)::bigint FROM (
		SELECT dia, custo_microusd FROM ia_gastos_totais WHERE dimensao = $2 AND chave = $3 AND `+mes+`
		UNION ALL
		SELECT dia, custo_microusd FROM ia_gastos WHERE estado = 'reservado' AND created_at > now() - make_interval(secs => $4) AND `+mes+filtro+`) x`,
		dia, dimensao, chave, validadeReserva.Seconds()).Scan(&noDia, &noMes)
	return noDia, noMes, err
}

// gastoDaEmpresaHoje é o gasto do dia em dois números, numa consulta só: o total e o que conta para o teto da própria empresa (o total
// menos as origens de ForaDaCota).
func gastoDaEmpresaHoje(ctx context.Context, tx pgx.Tx, dia string) (total, daCota int64, err error) {
	var fora int64
	err = tx.QueryRow(ctx, `SELECT coalesce(sum(custo_microusd) FILTER (WHERE NOT fora), 0)::bigint, coalesce(sum(custo_microusd) FILTER (WHERE fora), 0)::bigint FROM (
		SELECT custo_microusd, dimensao = 'origem' AS fora FROM ia_gastos_totais WHERE dia = $1::date AND ((dimensao = 'empresa' AND chave = '') OR (dimensao = 'origem' AND chave = ANY($2)))
		UNION ALL
		SELECT custo_microusd, f FROM ia_gastos, LATERAL (VALUES (false), (true)) v(f)
			WHERE estado = 'reservado' AND created_at > now() - make_interval(secs => $3) AND dia = $1::date AND (NOT f OR origem = ANY($2))) x`,
		dia, ForaDaCota, validadeReserva.Seconds()).Scan(&total, &fora)
	return total, total - fora, err
}
