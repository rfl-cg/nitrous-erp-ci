package eventos

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/estoque/lotesql"
	"nitrous/api/internal/platform/sqlpedido"
)

// NOT-02 e LOT-01: avisos do sino que nascem da passagem do tempo usam a mesma rotina diária (sem outro agendador).
// A marca é por fato e marco; a janela de cada tipo limita o que uma passagem olha, para a primeira rodada numa empresa antiga
// não despejar o passado inteiro.

// Pedido parado: venda aprovada que ainda não lançou o financeiro há mais de N dias (vendas_config.pedido_parado_dias; padrão 3;
// 0 desliga). Só olha as vendas dos últimos 30 dias depois do prazo. A marca vive até a venda sair da janela com o prazo máximo (90 dias).
const janelaPedidoParadoTempo = `
		SELECT pd.data_venda AS k1, pd.id AS k2, pd.loja_id, j.chave, pd.numero_venda, pd.cliente_id, pd.total, (@dia::date - pd.data_venda) AS dias
		FROM pedidos pd JOIN situacoes_pedido sp ON sp.id = pd.situacao_venda_id
		CROSS JOIN LATERAL (SELECT coalesce((SELECT (config->>'pedido_parado_dias')::int FROM vendas_config WHERE tenant_id = app_tenant()), 3) AS n) c
		CROSS JOIN LATERAL (SELECT 'pedido.parado:' || pd.id AS chave) j
		WHERE pd.tenant_id = app_tenant() AND ` + sqlpedido.AprovadaSemFinanceiro + `
		  AND c.n > 0 AND pd.data_venda IS NOT NULL AND pd.data_venda < @dia::date - c.n
		  AND pd.data_venda >= @dia::date - c.n - @janela_vencido::int`

func pedidoParadoTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, PedidoParado, janelaPedidoParadoTempo, "FOR SHARE OF pd", `
		SELECT j.*, j.k2 AS id, j.k1 + 90 + @janela_vencido::int + 1 AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'numero_venda', j.numero_venda, 'loja_id', j.loja_id, 'cliente_id', j.cliente_id,
				'total', j.total::text, 'data_venda', j.k1, 'dias', j.dias) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia, "janela_vencido": JanelaVencido})
}

// Meta em risco: a meta da loja (sem vendedor) no mês de @dia, com pelo menos 7 dias fechados, cujo ritmo até ontem projeta
// menos de 80% da meta. O realizado é o do painel: vendas (sem as devoluções concluídas) pelo mesmo critério dos relatórios.
// A marca leva a semana ISO: no máximo um aviso por meta e semana.
const janelaMetaEmRiscoTempo = `
		SELECT m.mes AS k1, m.id AS k2, m.loja_id, j.chave, m.valor, r.realizado, f.fechados, f.dias_mes,
			r.realizado / f.fechados * f.dias_mes AS projecao
		FROM metas_venda m JOIN lojas lj ON lj.id = m.loja_id AND lj.ativo
		CROSS JOIN LATERAL (SELECT extract(day FROM @dia::date)::int - 1 AS fechados,
			extract(day FROM (date_trunc('month', @dia::date) + interval '1 month - 1 day'))::int AS dias_mes) f
		CROSS JOIN LATERAL (SELECT
			coalesce((SELECT sum(p.total) FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id
				WHERE p.tenant_id = app_tenant() AND p.loja_id = m.loja_id AND p.deleted_at IS NULL AND p.etapa = 'venda' AND s.lanca_financeiro
				  AND p.data_venda >= m.mes AND p.data_venda < @dia::date), 0)
			- coalesce((SELECT sum(d.valor) FROM devolucoes d JOIN pedidos pp ON pp.id = d.pedido_id
				WHERE d.tenant_id = app_tenant() AND pp.loja_id = m.loja_id AND d.situacao = 'concluida'
				  AND d.created_at::date >= m.mes AND d.created_at::date < @dia::date), 0) AS realizado) r
		CROSS JOIN LATERAL (SELECT 'meta.em_risco:' || m.id || ':' || to_char(@dia::date, 'IYYY-IW') AS chave) j
		WHERE m.tenant_id = app_tenant() AND m.vendedor_id IS NULL AND m.mes = date_trunc('month', @dia::date)::date
		  AND m.valor > 0 AND f.fechados >= 7 AND r.realizado / f.fechados * f.dias_mes < m.valor * 0.8`

func metaEmRiscoTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, MetaEmRisco, janelaMetaEmRiscoTempo, "FOR SHARE OF m", `
		SELECT j.*, j.k2 AS id, @dia::date + 14 AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'loja_id', j.loja_id, 'mes', to_char(j.k1, 'YYYY-MM'), 'meta', j.valor::text,
				'realizado', round(j.realizado, 2)::text, 'projecao', round(j.projecao, 2)::text,
				'pct', round(j.projecao * 100 / j.valor, 1)::text) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia})
}

// Lote vencendo: lote com saldo que vence em até 30 dias; o marco (30, 15 ou 7 dias) é o menor que ainda cobre a validade.
const janelaLoteVencendoTempo = `
		SELECT l.validade AS k1, ll.lote_id AS k2, ll.loja_id, j.chave, l.item_id, ll.atual, l.validade - @dia::date AS dias
		FROM ` + lotesql.De + `
		CROSS JOIN LATERAL (SELECT 'lote.vencendo:' || ll.lote_id || ':' || ll.loja_id || ':' ||
			CASE WHEN l.validade <= @dia::date + 7 THEN 7 WHEN l.validade <= @dia::date + 15 THEN 15 ELSE 30 END AS chave) j
		WHERE ll.tenant_id = app_tenant() AND lo.ativo AND ` + lotesql.ComSaldo + `
		  AND l.validade BETWEEN @dia::date AND @dia::date + 30`

func loteVencendoTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, LoteVencendo, janelaLoteVencendoTempo, "FOR SHARE OF ll", `
		SELECT j.*, j.k2 AS id, j.k1 AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'loja_id', j.loja_id, 'item_id', j.item_id, 'validade', j.k1,
				'dias', j.dias, 'saldo', j.atual::text) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia})
}

// Lote vencido: venceu nos últimos 30 dias e ainda tem saldo. Um aviso por lote e loja.
const janelaLoteVencidoTempo = `
		SELECT l.validade AS k1, ll.lote_id AS k2, ll.loja_id, j.chave, l.item_id, ll.atual, l.validade - @dia::date AS dias
		FROM ` + lotesql.De + `
		CROSS JOIN LATERAL (SELECT 'lote.vencido:' || ll.lote_id || ':' || ll.loja_id AS chave) j
		WHERE ll.tenant_id = app_tenant() AND lo.ativo AND ` + lotesql.ComSaldo + `
		  AND l.validade BETWEEN @dia::date - @janela_vencido::int AND @dia::date - 1`

func loteVencidoTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, LoteVencido, janelaLoteVencidoTempo, "FOR SHARE OF ll", `
		SELECT j.*, j.k2 AS id, j.k1 + @janela_vencido::int AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'loja_id', j.loja_id, 'item_id', j.item_id, 'validade', j.k1,
				'dias', j.dias, 'saldo', j.atual::text) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia, "janela_vencido": JanelaVencido})
}
