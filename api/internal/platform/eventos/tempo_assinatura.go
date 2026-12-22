package eventos

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ASS-01: o lembrete da e-Assinatura usa a mesma rotina diária. A empresa liga o lembrete em assinatura_lembretes (desligado por
// padrão). O documento entra quando a situação ainda exige assinatura, não há aceite, o último envio para assinatura
// (tabela assinatura_envios) tem `dias` dias ou mais e os lembretes já enviados não passaram do máximo. A marca é por
// documento e número de envios: o lembrete enviado vira um novo envio e gera a marca seguinte. O reenvio em si é do consumidor
// «assinaturas» (vendas); aqui só se publica o fato. Documento com aceite antigo e conteúdo alterado depois («alterado») não
// recebe lembrete: o estado depende do hash do conteúdo, que só o serviço de vendas calcula.
const janelaAssinaturaTempo = `
		SELECT u.dia AS k1, p.id AS k2, p.loja_id, j.chave, p.etapa, u.envios
		FROM assinatura_lembretes cfg
		JOIN pedidos p ON p.tenant_id = cfg.tenant_id
		JOIN situacoes_pedido s ON s.id = CASE WHEN p.etapa = 'venda' THEN p.situacao_venda_id ELSE p.situacao_orcamento_id END
		CROSS JOIN LATERAL (
			SELECT max(a.dia) AS dia, count(*)::int AS envios
			FROM assinatura_envios a WHERE a.tenant_id = p.tenant_id AND a.pedido_id = p.id
		) u
		CROSS JOIN LATERAL (SELECT 'assinatura.lembrete:' || p.id || ':' || u.envios AS chave) j
		WHERE cfg.tenant_id = app_tenant() AND cfg.ativo AND p.deleted_at IS NULL AND p.convertido_em IS NULL AND s.assinatura AND NOT s.cancela
		  AND u.dia IS NOT NULL AND u.dia + cfg.dias <= @dia::date AND u.envios <= cfg.maximo
		  AND NOT EXISTS (SELECT 1 FROM assinaturas x WHERE x.pedido_id = p.id)`

func assinaturaTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, AssinaturaLembrete, janelaAssinaturaTempo, "FOR SHARE OF p", `
		SELECT j.*, j.k2 AS id, j.k1 + 90 AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'loja_id', j.loja_id, 'etapa', j.etapa, 'envios', j.envios) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia})
}
