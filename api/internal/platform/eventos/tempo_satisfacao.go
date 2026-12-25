package eventos

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
)

// NPS-01: a pesquisa de satisfação usa a mesma rotina diária (sem outro agendador). Para cada venda entregue ou paga há
// «dias_apos» dias, de empresa com a pesquisa ligada e de cliente que consentiu receber e-mails, publica «satisfacao.devida»
// (uma vez por venda, pela marca). O envio em si é do consumidor «satisfacao»; aqui só se publica o fato.
//
// A data-base é a mais antiga entre a entrega (parada entregue) e a quitação (todas as contas a receber da venda baixadas).
// Só entram vendas cujo dia da pesquisa caiu nos últimos JanelaSatisfacao dias: ligar a função não manda e-mail sobre vendas antigas.
// Venda cancelada ou com devolução não recebe pesquisa. Um cliente recebe no máximo uma pesquisa a cada 30 dias.
const JanelaSatisfacao = 7

const janelaSatisfacaoTempo = `
		SELECT d.base AS k1, p.id AS k2, p.loja_id, j.chave, p.numero_venda, p.cliente_id, p.vendedor_id, cfg.dias_apos
		FROM pedidos p
		JOIN satisfacao_config cfg ON cfg.tenant_id = p.tenant_id AND cfg.ativo
		JOIN situacoes_pedido sv ON sv.id = p.situacao_venda_id AND sv.lanca_financeiro
		JOIN pessoas cl ON cl.id = p.cliente_id
		CROSS JOIN LATERAL (SELECT least(
			(SELECT min((pa.concluida_em AT TIME ZONE 'America/Sao_Paulo')::date) FROM entrega_paradas pa
				WHERE pa.pedido_id = p.id AND pa.status = 'entregue' AND pa.concluida_em IS NOT NULL),
			(SELECT max(l.data_baixa) FROM lancamentos l
				WHERE l.origem = 'venda' AND l.origem_id = p.id AND l.tipo = 'receber' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
				HAVING count(*) > 0 AND bool_and(l.valor_pago >= l.valor + l.juros - l.desconto))
		) AS base) d
		CROSS JOIN LATERAL (SELECT 'satisfacao.devida:' || p.id AS chave) j
		WHERE p.tenant_id = app_tenant() AND p.etapa = 'venda' AND p.deleted_at IS NULL AND p.canal_origem = 'normal'
		  AND d.base IS NOT NULL AND lower(sv.nome) NOT LIKE 'cancelad%'
		  AND NOT EXISTS (SELECT 1 FROM devolucoes dv WHERE dv.pedido_id = p.id)
		  AND d.base + cfg.dias_apos <= @dia::date AND d.base + cfg.dias_apos > @dia::date - @janela_satisfacao::int
		  AND (NOT EXISTS (SELECT 1 FROM satisfacao_config_lojas sl WHERE sl.tenant_id = p.tenant_id)
		       OR EXISTS (SELECT 1 FROM satisfacao_config_lojas sl WHERE sl.tenant_id = p.tenant_id AND sl.loja_id = p.loja_id))
		  AND cl.papel = 'cliente' AND cl.ativo AND cl.deleted_at IS NULL AND cl.promo_email_consentimento
		  AND btrim(coalesce(cl.email, '')) <> ''
		  AND NOT EXISTS (SELECT 1 FROM mk_bloqueios b WHERE b.email_normalizado = lower(btrim(cl.email)))
		  AND NOT EXISTS (SELECT 1 FROM pesquisas_satisfacao ps WHERE ps.cliente_id = cl.id AND ps.pedido_id <> p.id AND ps.estado <> 'ignorada'
		                  AND ps.created_at > now() - interval '30 days')`

func satisfacaoTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, SatisfacaoDevida, janelaSatisfacaoTempo, "FOR SHARE OF p", `
		SELECT j.*, j.k2 AS id, j.k1 + j.dias_apos + @janela_satisfacao::int AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'loja_id', j.loja_id, 'cliente_id', j.cliente_id, 'vendedor_id', j.vendedor_id,
				'numero_venda', j.numero_venda) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia, "janela_satisfacao": JanelaSatisfacao})
}

// PublicarSatisfacaoAgora publica «satisfacao.devida» da empresa do contexto para hoje, sem esperar a rotina diária (que já pode ter
// passado). Só serve à rota de teste de dev/test; as marcas impedem a repetição. Devolve quantos eventos publicou.
func (x *Despachante) PublicarSatisfacaoAgora(ctx context.Context) (int, error) {
	var lote loteTempo
	err := x.tempoTx(ctx, func(tx pgx.Tx) (err error) {
		lote, err = satisfacaoTempo(ctx, tx, br.Hoje())
		return err
	})
	return lote.publicados, err
}
