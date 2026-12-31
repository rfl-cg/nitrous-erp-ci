package eventos

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/pontos"
)

// FID-01: a mesma rotina diária lança a expiração dos pontos vencidos e avisa o cliente dos pontos que estão para vencer.
// O aviso sai só para cliente que aceitou receber promoções por e-mail (pessoas.promo_email_consentimento). A marca é por
// cliente e data do próximo vencimento: repetir a passagem não reavisa. O envio do e-mail é do consumidor «fidelidade».
//
// «Pontos a vencer» = o que resta dos lotes que vencem até a antecedência da loja do lote (cada lote desconta os estornos que saíram
// dele; a conta é a de pontos.SQLAVencerLotes), menos o que já expirou. Antecedência 0 na loja, ou o programa desligado nela, desliga o aviso do lote
// (programa desligado não convida o cliente a gastar pontos: o resgate também fica bloqueado).
// Fora do aviso: endereço em mk_bloqueios (descadastro, spam, devolvido…) ou cliente sem e-mail.
// O lote zerado numa mesclagem não conta para a data; o todo devolvido conta, como sempre contou (a data é a chave do aviso já mandado).
var janelaFidelidadeTempo = `
		SELECT s.primeiro AS k1, p.id AS k2, s.loja_id, j.chave, s.a_vencer
		FROM pessoas p
		CROSS JOIN LATERAL (
			SELECT (array_agg(l.loja_id ORDER BY l.expira_em) FILTER (WHERE ` + fidelidadeNaJanela + ` AND l.expira_em >= @dia::date AND (l.rest > 0 OR NOT l.acerto)))[1] AS loja_id,
				min(l.expira_em) FILTER (WHERE ` + fidelidadeNaJanela + ` AND l.expira_em >= @dia::date AND (l.rest > 0 OR NOT l.acerto)) AS primeiro,
				` + pontos.SQLAVencerLotes("p.id", fidelidadeNaJanela) + `::int AS a_vencer
			FROM (` + pontos.SQLLotes("p.id") + `) l LEFT JOIN fidelidade_config c ON c.tenant_id = app_tenant() AND c.loja_id = l.loja_id
		) s
		CROSS JOIN LATERAL (SELECT 'fidelidade.vencendo:' || p.id || ':' || s.primeiro AS chave) j
		WHERE p.tenant_id = app_tenant() AND p.papel = 'cliente' AND p.deleted_at IS NULL AND p.promo_email_consentimento
		  AND btrim(coalesce(p.email, '')) <> ''
		  AND NOT EXISTS (SELECT 1 FROM mk_bloqueios b WHERE b.tenant_id = app_tenant() AND b.email_normalizado = lower(btrim(p.email)))
		  AND s.primeiro IS NOT NULL AND s.a_vencer > 0`

// fidelidadeNaJanela são os lotes (alias l, configuração da loja do lote em c) que entram no aviso.
const fidelidadeNaJanela = `l.expira_em IS NOT NULL AND coalesce(c.ativo, false) AND coalesce(c.avisar_dias, 30) > 0 AND l.expira_em <= @dia::date + coalesce(c.avisar_dias, 30)`

func fidelidadeTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	expirados, err := pontos.Expirar(ctx, tx, dia, limiteTempo)
	if err != nil {
		return loteTempo{}, err
	}
	lote, err := publicarTempo(ctx, tx, FidelidadePontosVencendo, janelaFidelidadeTempo, "FOR SHARE OF p", `
		SELECT j.*, j.k2 AS id, j.k1 AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'loja_id', j.loja_id, 'pontos', j.a_vencer, 'vence_em', j.k1, 'dias', j.k1 - @dia::date) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia})
	if err != nil {
		return lote, err
	}
	lote.selecionados = max(lote.selecionados, expirados) // lote cheio de expirações: o dia fica pendente e a próxima passagem continua
	return lote, nil
}
