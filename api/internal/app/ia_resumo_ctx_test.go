package app_test

import (
	"context"
	"testing"

	"nitrous/api/internal/platform/mail"
)

// ROB-76: a marca «e-mail enviado» do resumo é gravada numa transação sem cancelamento. Se o cliente (ou o job) cancela o contexto
// durante o envio, o UPDATE ainda tem de gravar `enviado_email_em`; sem a marca, a próxima rodada mandava o mesmo resumo de novo.
func TestIAResumoEnviadoEmailGravaMesmoComContextoCancelado(t *testing.T) {
	h := setup(t)
	novoAppResumo(t, h, nil)
	c := novoCenarioResumo(t, h, "Resumo Cancela")
	c.config(t, nil)

	ctx, cancelar := context.WithCancel(tenantCtx(t, h, "Resumo Cancela"))
	defer cancelar()
	h.app.Mail.(*mail.Memoria).AoEnviar = func(context.Context, mail.Msg) { cancelar() } // o cliente cai no meio do envio
	_ = h.app.IAResumo.RodarEmpresa(ctx, c.agora, true)
	if ctx.Err() == nil {
		t.Fatal("o envio não chegou a cancelar o contexto: o teste não provou nada")
	}

	var enviados, pendentes int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE enviado_email_em IS NOT NULL), count(*) FILTER (WHERE enviado_email_em IS NULL)
		FROM ia_resumos WHERE email_pedido AND NOT previa`).Scan(&enviados, &pendentes); err != nil {
		t.Fatal(err)
	}
	if enviados == 0 || pendentes != 0 {
		t.Fatalf("depois do envio com o contexto cancelado, todo resumo enviado deve ter a marca: marcados=%d sem marca=%d", enviados, pendentes)
	}
}
