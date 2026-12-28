package pontos

// A conta de «o que vence» é uma só, para a rotina diária, o saldo disponível e o aviso: cada lote de ganho vale o que ele rendeu menos os
// estornos que saíram dele; o que consome (resgate, expiração, estorno sem lote) sai dos lotes que vencem primeiro (SQLConsumo). Depois de
// uma mesclagem (FID-03) há duas marcas a mais, que sem mesclagem não existem:
//   - a dívida que veio de antes (MotivoDivida) só pesa nos lotes criados depois dela: não consome lote que já existia no outro cadastro;
//   - lote acertado na mesclagem (copiado, ou com o usado baixado) que fica negativo por uma devolução volta a consumir os outros lotes.

// SQLConsumo é a condição (sobre a linha do livro de alias a) do que consome os lotes mais antigos primeiro, fora a expiração: resgate,
// estorno sem lote e o acerto da mesclagem (linha sem lote que anula o que já tinha sido baixado nos lotes).
func SQLConsumo(a string) string {
	return "(" + a + ".tipo = 'resgate' OR (" + a + ".ganho_id IS NULL AND (" + a + ".motivo = 'mesclagem' OR (" + a + ".tipo = 'estorno' AND " + a + ".motivo <> 'mesclagem_divida'))))"
}

// sqlDoCliente é o FROM/WHERE das linhas do cliente da expressão cli com o alias a.
func sqlDoCliente(a, cli string) string {
	return `fidelidade_movimentos ` + a + ` WHERE ` + a + `.tenant_id = app_tenant() AND ` + a + `.cliente_id = ` + cli
}

// SQLLotes são os lotes do cliente: id, loja_id, expira_em, created_at, rest (pode ser negativo), acerto e novo (criado depois da dívida
// trazida por mesclagem).
func SQLLotes(cli string) string {
	return `SELECT lm.id, lm.loja_id, lm.expira_em, lm.created_at,
			(lm.pontos + coalesce((SELECT sum(le.pontos) FROM fidelidade_movimentos le WHERE le.tenant_id = app_tenant() AND le.ganho_id = lm.id AND le.tipo = 'estorno'), 0))::int AS rest,
			(lm.motivo = 'mesclagem' OR EXISTS (SELECT 1 FROM fidelidade_movimentos la WHERE la.tenant_id = app_tenant() AND la.ganho_id = lm.id AND la.tipo = 'estorno' AND la.motivo = 'mesclagem')) AS acerto,
			coalesce(lm.id > (SELECT ld.id FROM ` + sqlDoCliente("ld", cli) + ` AND ld.motivo = 'mesclagem_divida' ORDER BY ld.id DESC LIMIT 1), false) AS novo
		FROM ` + sqlDoCliente("lm", cli) + ` AND lm.tipo = 'ganho' AND lm.motivo <> 'mesclagem_divida' AND (lm.motivo <> 'mesclagem' OR lm.ganho_id IS NOT NULL)`
}

// SQLConsumido é o total (positivo) que o cliente já consumiu dos lotes: resgates, expirações e o que SQLConsumo cobre.
func SQLConsumido(cli string) string {
	return `(SELECT coalesce(-sum(lc.pontos), 0) FROM ` + sqlDoCliente("lc", cli) + ` AND (` + SQLConsumo("lc") + ` OR lc.tipo = 'expiracao'))`
}

// SQLDivida é a dívida (positiva) trazida por mesclagem, que só os lotes novos pagam.
func SQLDivida(cli string) string {
	return `(SELECT greatest(-coalesce(sum(lv.pontos), 0), 0) FROM ` + sqlDoCliente("lv", cli) + ` AND lv.motivo = 'mesclagem_divida')`
}

// SQLAVencerLotes é o que ainda vale dos lotes (alias l, saídos de SQLLotes) que passam no filtro. É uma expressão de agregação: o FROM
// de quem chama é a subconsulta SQLLotes com o alias l, inteira (sem WHERE), porque o negativo de um lote conta mesmo fora do filtro.
func SQLAVencerLotes(cli, filtro string) string {
	return `greatest(coalesce(sum(greatest(l.rest, 0)) FILTER (WHERE (` + filtro + `) AND NOT l.novo), 0)
			+ greatest(coalesce(sum(greatest(l.rest, 0)) FILTER (WHERE (` + filtro + `) AND l.novo), 0) - ` + SQLDivida(cli) + `, 0)
			- ` + SQLConsumido(cli) + ` - coalesce(sum(greatest(-l.rest, 0)) FILTER (WHERE l.acerto), 0), 0)`
}

// SQLAVencer devolve a subconsulta (em pontos) do que ainda vale e vence até a data `ate`, para o cliente da expressão `cli`.
// Serve à expiração, ao saldo resgatável e à ficha.
func SQLAVencer(cli, ate string) string {
	return `(SELECT ` + SQLAVencerLotes(cli, `l.expira_em <= `+ate) + ` FROM (` + SQLLotes(cli) + `) l)`
}
