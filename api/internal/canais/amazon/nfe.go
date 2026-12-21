package amazon

import (
	"context"
	"crypto/md5" //nolint:gosec // o ContentMD5Value da Amazon é um MD5 do conteúdo, só para conferir a integridade
	"encoding/base64"
	"net/url"

	"nitrous/api/internal/canais/conector"
)

// EnviarNFe leva o XML autorizado da NF-e ao envio do pedido quando a Amazon está esperando a nota (invoiceStatus NOT_FOUND ou
// ERRORED). Nota já em análise ou aceita não é enviada de novo (a repetição é segura); pedido que a Amazon não manda emitir
// (NOT_REQUIRED, ou INVOICE_BY_AMAZON) recusa com o motivo. O envio é POST /fba/outbound/brazil/v0/shipments/{shipmentId}/invoice
// (Shipment Invoicing API v0) com o XML em base64 e o MD5 dele; o shipmentId é o fulfillmentOrderId do pedido.
func (c *Conector) EnviarNFe(ctx context.Context, cr conector.Credencial, pedidoExtID, chave string, xml []byte) error {
	if err := conector.ConferirNFe(chave, xml); err != nil {
		return err
	}
	ped, err := c.pedidoBruto(ctx, cr, pedidoExtID)
	if err != nil {
		return err
	}
	switch ped.estadoNota() {
	case "ACCEPTED", "PROCESSING":
		return nil
	case "NOT_REQUIRED":
		return &conector.ErrRegra{Codigo: "nao_exigida", Msg: "A Amazon não pede nota fiscal para este pedido."}
	}
	if len(ped.PedidosDeEnvio) == 0 || ped.PedidosDeEnvio[0].ID == "" {
		return &conector.ErrRegra{Codigo: "sem_envio", Msg: "Este pedido não tem envio na Amazon; a nota não é enviada pela API."}
	}
	soma := md5.Sum(xml) //nolint:gosec
	r, err := c.chamar(ctx, cr, "POST", "/fba/outbound/brazil/v0/shipments/"+url.PathEscape(string(ped.PedidosDeEnvio[0].ID))+"/invoice",
		map[string]any{"InvoiceContent": base64.StdEncoding.EncodeToString(xml), "MarketplaceId": MarketplaceBR, "ContentMD5Value": base64.StdEncoding.EncodeToString(soma[:])})
	if err != nil {
		return err
	}
	return traduzir(r)
}
