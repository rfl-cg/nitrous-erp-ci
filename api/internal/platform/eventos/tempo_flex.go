package eventos

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// CRM-G11: o saldo flex do vendedor zera na virada do mês (America/Sao_Paulo). O livro não é mexido: o mês novo começa sem
// movimento, e o saldo é a soma do mês corrente. Esta varredura só avisa o que foi zerado: um evento «flex.mes_fechado» por
// vendedor com saldo diferente de zero no mês que acabou, uma vez por vendedor e mês (marca). Só roda com o flex ligado.
// O «dia» da varredura já é o de Brasília, então a virada do mês é a do relógio de lá.
const janelaFlexTempo = `
		SELECT p.periodo AS k1, f.id AS k2, coalesce((SELECT fl.loja_id FROM funcionario_lojas fl WHERE fl.funcionario_id = f.id ORDER BY fl.loja_id LIMIT 1),
			(SELECT l.id FROM lojas l ORDER BY l.id LIMIT 1)) AS loja_id, j.chave, p.saldo
		FROM funcionarios f
		CROSS JOIN LATERAL (SELECT (date_trunc('month', @dia::date) - interval '1 month')::date AS periodo) mes
		CROSS JOIN LATERAL (
			SELECT mes.periodo, sum(m.valor) AS saldo FROM flex_movimentos m WHERE m.funcionario_id = f.id AND m.periodo = mes.periodo
		) p
		CROSS JOIN LATERAL (SELECT 'flex.mes_fechado:' || f.id || ':' || p.periodo AS chave) j
		WHERE f.tenant_id = app_tenant() AND p.saldo <> 0 AND EXISTS (SELECT 1 FROM flex_config c WHERE c.ativo)`

// Orçamento vencido (validade_ate já passou) devolve o saldo flex que o desconto consumiu, como o orçamento perdido (decisão do
// Rafael, 03/12/2026). Mês já encerrado nunca é devolvido: só entra quem não tem consumo líquido de mês anterior; a marca de autorização do código de gerente é zerada junto. Reabrir
// (prorrogar a validade) cobra de novo pelo caminho normal do pedido. O reembolso é o próprio marcador: depois dele o consumo
// líquido do orçamento é zero e ele sai da seleção, então repetir a rodada não devolve duas vezes. Cada devolução publica
// «flex.orcamento_expirado» na mesma transação.
const candidatosFlexExpirado = `
		SELECT p.id AS pedido_id, m.funcionario_id, p.numero_orcamento, p.loja_id, -sum(m.valor) FILTER (WHERE m.tipo = 'consumo_desconto') AS consumo
		FROM pedidos p JOIN flex_movimentos m ON m.pedido_id = p.id
		WHERE p.tenant_id = app_tenant() AND p.etapa = 'orcamento' AND p.numero_venda IS NULL AND p.deleted_at IS NULL AND p.motivo_perda_id IS NULL
		  AND p.validade_ate < @dia::date
		GROUP BY p.id, m.funcionario_id, p.numero_orcamento, p.loja_id
		HAVING sum(m.valor) FILTER (WHERE m.tipo = 'consumo_desconto') < 0
		  AND coalesce(sum(m.valor) FILTER (WHERE m.tipo = 'consumo_desconto' AND m.periodo < flex_periodo()), 0) = 0`

func flexExpiradosTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	// trava os vendedores em ordem (a mesma trava do pacote flex) e só então lê de novo: o consumo pode ter mudado
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text || ':flex:' || d.f::text, 0))
		FROM (SELECT DISTINCT funcionario_id AS f FROM (`+candidatosFlexExpirado+` ORDER BY 1 LIMIT @limite) c ORDER BY 1 LIMIT @limite) d`, pgx.NamedArgs{"dia": dia, "limite": limiteTempo}); err != nil {
		return loteTempo{}, err
	}
	rows, err := tx.Query(ctx, `WITH cand AS (`+candidatosFlexExpirado+` ORDER BY 1 LIMIT @limite), devolvidos AS (
			INSERT INTO flex_movimentos (tenant_id, funcionario_id, tipo, valor, pedido_id, motivo, ator_nome)
			SELECT app_tenant(), funcionario_id, 'consumo_desconto', consumo, pedido_id, 'Orçamento nº ' || numero_orcamento || ' vencido: saldo devolvido', 'Sistema' FROM cand
			RETURNING pedido_id, funcionario_id, valor),
		marcas AS (
			INSERT INTO flex_movimentos (tenant_id, funcionario_id, tipo, valor, excesso_autorizado, pedido_id, motivo, ator_nome, criado_em)
			SELECT app_tenant(), funcionario_id, 'autorizacao_gerente', 0, 0, pedido_id, 'Orçamento nº ' || numero_orcamento || ' vencido: autorização zerada', 'Sistema', clock_timestamp() FROM cand
			WHERE coalesce((SELECT x.excesso_autorizado FROM flex_movimentos x WHERE x.pedido_id = cand.pedido_id AND x.tipo = 'autorizacao_gerente' ORDER BY x.criado_em DESC, x.id DESC LIMIT 1), 0) > 0)
		SELECT d.pedido_id, c.loja_id, d.funcionario_id, d.valor::text, c.numero_orcamento FROM devolvidos d JOIN cand c USING (pedido_id)`,
		pgx.NamedArgs{"dia": dia, "limite": limiteTempo})
	if err != nil {
		return loteTempo{}, err
	}
	defer rows.Close()
	var lote pgx.Batch
	var res loteTempo
	for rows.Next() {
		var pedido, loja, func_ uuid.UUID
		var valor string
		var numero int64
		if err := rows.Scan(&pedido, &loja, &func_, &valor, &numero); err != nil {
			return loteTempo{}, err
		}
		res.selecionados++
		sql, args, err := comando(ctx, FlexOrcamentoExpirado, pedido, map[string]any{"id": pedido, "loja_id": loja, "funcionario_id": func_, "numero": numero, "saldo_devolvido": valor},
			func(*uuid.UUID) *uuid.UUID { return &loja })
		if err != nil {
			return loteTempo{}, err
		}
		lote.Queue(sql, args...)
	}
	if err := rows.Err(); err != nil {
		return loteTempo{}, err
	}
	rows.Close()
	res.publicados = lote.Len()
	if res.publicados == 0 {
		return res, nil
	}
	return res, tx.SendBatch(ctx, &lote).Close()
}

func flexTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	fechados, err := flexMesFechadoTempo(ctx, tx, dia)
	if err != nil {
		return fechados, err
	}
	expirados, err := flexExpiradosTempo(ctx, tx, dia)
	return loteTempo{selecionados: fechados.selecionados + expirados.selecionados, publicados: fechados.publicados + expirados.publicados}, err
}

func flexMesFechadoTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, FlexMesFechado, janelaFlexTempo, "FOR SHARE OF f", `
		SELECT j.*, j.k2 AS id, (date_trunc('month', @dia::date) + interval '1 month')::date + 1 AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'loja_id', j.loja_id, 'periodo', to_char(j.k1, 'YYYY-MM'), 'saldo', j.saldo::text) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia})
}
