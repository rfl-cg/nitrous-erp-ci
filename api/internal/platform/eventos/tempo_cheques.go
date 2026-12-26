package eventos

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// CHQ-01: no dia do «bom para» o cheque recebido que ainda está na carteira gera um aviso no sino («cheque.bom_para»), na mesma rotina
// diária (sem outro agendador). A marca é por cheque e data: retomar um dia ou repetir um lote não avisa de novo. Cheque já depositado,
// repassado ou excluído não é candidato. O consumidor «sino» (notificacoes) decide quem recebe: quem tem financeiro.cheques.ver na loja.
const janelaChequesTempo = `
		SELECT c.bom_para AS k1, c.id AS k2, c.loja_id, j.chave, c.numero, c.valor, c.emitente, c.cliente_id
		FROM cheques c
		CROSS JOIN LATERAL (SELECT 'cheque.bom_para:' || c.id || ':' || c.bom_para AS chave) j
		WHERE c.tenant_id = app_tenant() AND c.status = 'em_carteira'
		  AND c.bom_para = @dia::date`

func chequesTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, ChequeBomPara, janelaChequesTempo, "FOR SHARE OF c", `
		SELECT j.*, j.k2 AS id, j.k1 + 7 AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'loja_id', j.loja_id, 'numero', j.numero, 'valor', j.valor::text, 'bom_para', j.k1,
				'emitente', j.emitente, 'cliente_id', j.cliente_id) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia})
}
