package seguranca

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
)

// ANOM-01 (permissoes-v2.md §21): aprovação sem olhar, aprovação cruzada e delegações concentradas, nas regras do PERM-28 (mesma rotina,
// mesma configuração, mesmo alerta). Só avisam: nada é recusado.

// sqlDecisoes são as decisões de pessoas sobre pedidos de alçada desde $1: os votos (PERM-13) e, para o que não tem voto, a decisão gravada no
// próprio pedido. O código do gerente no balcão (canal «presencial») não entra: ele não vem da caixa de aprovações.
const sqlDecisoes = `WITH decisoes AS (
	SELECT usuario_id AS quem, aprovacao_id AS id, aprovado, criado_em AS em FROM aprovacao_votos WHERE criado_em >= $1
	UNION ALL
	SELECT a.decisor_id, a.id, a.estado <> 'rejeitada', a.decidida_em FROM aprovacoes a
	WHERE a.decisor_id IS NOT NULL AND a.decidida_em >= $1 AND a.canal_decisao IS DISTINCT FROM 'presencial'
		AND NOT EXISTS (SELECT 1 FROM aprovacao_votos v WHERE v.aprovacao_id = a.id AND v.usuario_id = a.decisor_id))`

// diaDaUltimaHora e mesDaUltimaHora são o começo (meia-noite de Brasília) do dia e do mês de uma hora atrás: a rodada logo depois da virada
// ainda enxerga o fim do período anterior.
func diaDaUltimaHora() time.Time {
	d, _ := br.DataISOEm(br.DataEm(relogio().Add(-time.Hour)), br.Fuso)
	return d
}

func mesDaUltimaHora() time.Time {
	return br.InicioMesEm(br.DiaEmBrasilia(relogio().Add(-time.Hour)), br.Fuso)
}

// regraCarimbo: mais de N decisões da mesma pessoa no dia com intervalo mediano menor que S segundos. O tempo de análise que decide o alerta é o
// intervalo entre uma decisão e a seguinte; o tempo entre abrir o pedido e decidir (PERM-28b, quando a abertura ficou registrada) só vai no
// detalhe, para não mudar o que avisa hoje.
func regraCarimbo(ctx context.Context, tx pgx.Tx, l LimitesAnomalia) ([]AchadoAnomalia, error) {
	rows, err := tx.Query(ctx, sqlDecisoes+`, intervalos AS (
		SELECT quem, dia, extract(epoch FROM em - lag(em) OVER (PARTITION BY quem, dia ORDER BY em)) AS seg, analise
		FROM (SELECT d.quem, d.em, (d.em AT TIME ZONE 'America/Sao_Paulo')::date AS dia, extract(epoch FROM d.em - o.aberta_em) AS analise
			FROM decisoes d LEFT JOIN aprovacao_aberturas o ON o.aprovacao_id = d.id AND o.usuario_id = d.quem) d)
	SELECT quem, dia, count(*)::int, (percentile_cont(0.5) WITHIN GROUP (ORDER BY seg))::float8, (percentile_cont(0.5) WITHIN GROUP (ORDER BY analise))::float8 FROM intervalos
	GROUP BY quem, dia HAVING count(*) > $2 AND percentile_cont(0.5) WITHIN GROUP (ORDER BY seg) < $3::float8`,
		diaDaUltimaHora(), l.CarimboDecisoes, l.CarimboSegundos)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AchadoAnomalia, error) {
		var u uuid.UUID
		var dia time.Time
		var n int
		var mediana float64
		var analise *float64
		err := r.Scan(&u, &dia, &n, &mediana, &analise)
		detalhe := map[string]any{"decisoes": n, "mediana_segundos": mediana}
		if analise != nil {
			detalhe["mediana_abrir_decidir_segundos"] = *analise
		}
		return AchadoAnomalia{UsuarioID: u, Chave: "car:" + u.String() + ":" + dia.Format(br.LayoutData),
			Texto: fmt.Sprintf("%%s decidiu %d pedidos de aprovação em %s, metade deles menos de %d segundos depois do anterior (alerta acima de %d decisões).",
				n, br.DataBRDe(dia), l.CarimboSegundos, l.CarimboDecisoes),
			Detalhe: detalhe}, err
	})
}

// regraCircular: no mesmo mês, A aprova mais de N pedidos de B e B aprova mais de N pedidos de A.
func regraCircular(ctx context.Context, tx pgx.Tx, l LimitesAnomalia) ([]AchadoAnomalia, error) {
	rows, err := tx.Query(ctx, sqlDecisoes+`, pares AS (
		SELECT d.quem AS a, p.solicitante_usuario_id AS b, date_trunc('month', d.em AT TIME ZONE 'America/Sao_Paulo')::date AS mes, count(DISTINCT d.id)::int AS n
		FROM decisoes d JOIN aprovacoes p ON p.id = d.id
		WHERE d.aprovado AND p.solicitante_usuario_id <> d.quem
		GROUP BY 1, 2, 3 HAVING count(DISTINCT d.id) > $2)
	SELECT x.a, x.b, u.nome, x.mes, x.n, y.n FROM pares x
	JOIN pares y ON y.a = x.b AND y.b = x.a AND y.mes = x.mes
	JOIN users u ON u.id = x.b WHERE x.a < x.b`, mesDaUltimaHora(), l.CircularPedidos)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AchadoAnomalia, error) {
		var a, b uuid.UUID
		var nome string
		var mes time.Time
		var deB, deA int
		err := r.Scan(&a, &b, &nome, &mes, &deB, &deA)
		return AchadoAnomalia{UsuarioID: a, Envolvidos: []uuid.UUID{b}, Chave: fmt.Sprintf("cir:%s:%s:%s", a, b, mes.Format(br.LayoutData)),
			Texto: fmt.Sprintf("%%s e %s aprovaram pedidos um do outro em %s: %d num sentido e %d no outro (alerta acima de %d em cada).",
				nome, br.DataBRDe(mes)[3:], deB, deA, l.CircularPedidos),
			Detalhe: map[string]any{"outra_pessoa_id": b, "aprovados_da_outra": deB, "aprovados_pela_outra": deA}}, err
	})
}

// regraDelegacaoCadeia: a pessoa tem agora delegações ativas de N ou mais pessoas diferentes. A chave é o conjunto de quem delega: avisa de
// novo quando entra alguém que nenhum aviso anterior citou, inclusive uma delegação agendada que começa; quando o conjunto só diminui, não.
func regraDelegacaoCadeia(ctx context.Context, tx pgx.Tx, l LimitesAnomalia) ([]AchadoAnomalia, error) {
	rows, err := tx.Query(ctx, `WITH atual AS (
		SELECT para_usuario_id AS para, array_agg(DISTINCT de_usuario_id::text ORDER BY de_usuario_id::text) AS quem
		FROM delegacoes WHERE revogada_em IS NULL AND inicio <= now() AND fim > now()
		GROUP BY 1 HAVING count(DISTINCT de_usuario_id) >= $1)
	SELECT para, quem, md5(array_to_string(quem, ',')) FROM atual a
	WHERE NOT EXISTS (SELECT 1 FROM seguranca_alertas s WHERE s.tipo = $2 AND s.user_id = a.para AND s.detalhe->'delegantes' @> to_jsonb(a.quem))`,
		l.DelegacaoPessoas, DelegacaoCadeia)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AchadoAnomalia, error) {
		var u uuid.UUID
		var quem []string
		var resumo string
		err := r.Scan(&u, &quem, &resumo)
		return AchadoAnomalia{UsuarioID: u, Chave: "dlg:" + u.String() + ":" + resumo,
			Texto:   fmt.Sprintf("%%s está com acessos delegados por %d pessoas ao mesmo tempo (alerta a partir de %d).", len(quem), l.DelegacaoPessoas),
			Detalhe: map[string]any{"pessoas": len(quem), "delegantes": quem}}, err
	})
}
