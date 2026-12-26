package eventos

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// OE-17: a régua de cobrança usa a mesma rotina diária (sem outro agendador). Para cada conta a receber em aberto, de loja
// com a régua ligada e de cliente que não saiu da cobrança, publica «cobranca.passo» quando o dia de um passo chega.
// A marca é por conta, vencimento e passo. Só o passo mais alto já alcançado sai: quem aparece com 20 dias de atraso
// não recebe D+1, D+7 e D+15 de uma vez; os passos anteriores ficam marcados como «pulados».
// A marca e o evento saem na mesma transação do lote (como os outros tipos da W-01b): retomar um dia ou repetir um lote
// não reenvia nada. O envio em si (e-mail) é do consumidor «cobranca»; aqui só se publica o fato.

// A conta entra no lote enquanto o passo mais alto alcançado (alvo) não tiver marca. Fora da janela
// (passo mais alto + JanelaVencido dias de atraso) a conta deixa de ser candidata.
const janelaCobrancaTempo = `
		SELECT l.vencimento AS k1, l.id AS k2, l.loja_id, j.chave,
			l.numero, l.valor, l.pessoa_id, a.alvo, @dia::date - l.vencimento AS atraso
		FROM lancamentos l
		JOIN cobranca_lojas c ON c.tenant_id = l.tenant_id AND c.loja_id = l.loja_id AND c.regua_ativa
		CROSS JOIN LATERAL (
			SELECT max(p.dias) AS alvo FROM cobranca_passos p
			WHERE p.tenant_id = app_tenant() AND p.ativo AND p.dias <= @dia::date - l.vencimento
		) a
		CROSS JOIN LATERAL (SELECT 'cobranca.passo:' || l.id || ':' || l.vencimento || ':' || a.alvo AS chave) j
		WHERE l.tenant_id = app_tenant() AND l.tipo = 'receber' AND l.origem <> 'devolucao_compra' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
		  AND l.valor_pago < l.valor + l.juros - l.desconto
		  AND l.pessoa_id IS NOT NULL AND a.alvo IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM pedidos pc WHERE l.origem = 'venda' AND pc.id = l.origem_id AND pc.canal_origem = 'canal')
		  AND NOT EXISTS (SELECT 1 FROM cobranca_optout o WHERE o.tenant_id = l.tenant_id AND o.pessoa_id = l.pessoa_id)
		  AND ` + contaNaoImportada + `
		  AND l.vencimento >= @dia::date - (SELECT max(p.dias) FROM cobranca_passos p WHERE p.tenant_id = app_tenant() AND p.ativo) - @janela_vencido::int`

// Os passos anteriores ao alvo recebem marca de «pulado» no mesmo comando que marca o alvo.
const pulosCobrancaTempo = `, puladas AS (
		INSERT INTO evento_marcas (tenant_id, chave, expira_em)
		SELECT app_tenant(), 'cobranca.passo:' || c.id || ':' || c.k1 || ':' || p.dias, c.expira_em
		FROM candidatos c JOIN cobranca_passos p ON p.tenant_id = app_tenant() AND p.ativo AND p.dias < c.alvo
		ON CONFLICT DO NOTHING
	)`

func cobrancaTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempoCom(ctx, tx, CobrancaPasso, janelaCobrancaTempo, "FOR SHARE OF l", `
		SELECT j.*, j.k2 AS id,
			j.k1 + (SELECT max(p.dias) FROM cobranca_passos p WHERE p.tenant_id = app_tenant() AND p.ativo) + @janela_vencido::int AS expira_em,
			true AS avisar,
			jsonb_build_object('id', j.k2, 'numero', j.numero, 'loja_id', j.loja_id, 'pessoa_id', j.pessoa_id,
				'vencimento', j.k1, 'valor', j.valor::text, 'passo_dias', j.alvo, 'atraso', j.atraso) AS carga
		FROM selecionadas j`, pulosCobrancaTempo, pgx.NamedArgs{"dia": dia, "janela_vencido": JanelaVencido})
}

// PassoProjetado é o que a régua enviaria: no dia, quantas contas recebem o passo (dias de atraso) alvo.
type PassoProjetado struct {
	Dia   string
	Passo int
	Quant int
}

// ProjetarCobranca mostra, de «de» a «ate» (AAAA-MM-DD), o que a rotina diária publicaria, sem publicar nada: usa a MESMA seleção
// do despachante (janelaCobrancaTempo, uma vez por dia do intervalo) e as mesmas marcas de «já enviado» (evento_marcas). Cada conta
// entra uma vez só, no primeiro dia em que o passo mais alto alcançado ainda não tem marca. Só leitura (usada pela Agenda, AG-09b).
func ProjetarCobranca(ctx context.Context, tx pgx.Tx, de, ate string, lojas []uuid.UUID, filtrar bool) ([]PassoProjetado, error) {
	janela := strings.ReplaceAll(janelaCobrancaTempo, "@dia", "dias.dia")
	rows, err := tx.Query(ctx, `WITH dias AS (SELECT d::date AS dia FROM generate_series(@de::date, @ate::date, '1 day') d),
		previstas AS (
			SELECT s.chave, s.alvo, min(dias.dia) AS dia
			FROM dias CROSS JOIN LATERAL (`+janela+`
				AND `+semMarcaTempo+`) s
			WHERE NOT @filtrar OR s.loja_id = ANY(@lojas)
			GROUP BY s.chave, s.alvo
		)
		SELECT dia::text, alvo, count(*)::int FROM previstas GROUP BY dia, alvo ORDER BY dia, alvo`,
		pgx.NamedArgs{"de": de, "ate": ate, "janela_vencido": JanelaVencido, "filtrar": filtrar, "lojas": lojas})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PassoProjetado
	for rows.Next() {
		var p PassoProjetado
		if err := rows.Scan(&p.Dia, &p.Passo, &p.Quant); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// EMP-04: o fim do período de teste usa a mesma rotina diária. Para a empresa em teste, publica «teste.terminando» com 7, 3 e 1 dia
// de antecedência e quando o teste termina (até 3 dias depois, para quem ficou fora). Uma marca por data de fim e limiar: estender
// o teste (nova data) recomeça os avisos. O sino e o banner da tela vêm deste mesmo fato; nada é enviado por e-mail.
const janelaTesteTempo = `
		SELECT t.teste_ate AS k1, t.id AS k2, lj.id AS loja_id, j.chave, d.dias
		FROM tenants t
		CROSS JOIN LATERAL (SELECT l.id FROM lojas l WHERE l.ativo ORDER BY l.created_at, l.id LIMIT 1) lj
		CROSS JOIN LATERAL (SELECT (t.teste_ate AT TIME ZONE 'America/Sao_Paulo')::date - @dia::date AS dias) d
		CROSS JOIN LATERAL (
			SELECT 'teste.terminando:' || t.id || ':' || t.teste_ate::date || ':' ||
				CASE WHEN d.dias <= 0 THEN 0 WHEN d.dias <= 1 THEN 1 WHEN d.dias <= 3 THEN 3 ELSE 7 END AS chave
		) j
		WHERE t.id = app_tenant() AND t.situacao = 'teste' AND t.teste_ate IS NOT NULL AND d.dias BETWEEN -3 AND 7`

func testeTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, TesteTerminando, janelaTesteTempo, "FOR SHARE OF t", `
		SELECT j.*, j.loja_id AS id, (j.k1::date + 7) AS expira_em, true AS avisar,
			jsonb_build_object('id', j.loja_id, 'loja_id', j.loja_id, 'teste_ate', date_trunc('second', j.k1), 'dias', j.dias) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia})
}
