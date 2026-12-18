package magalu

import (
	"context"
	"encoding/base64"
	"net/url"

	"nitrous/api/internal/canais/conector"
)

// EnviarNFe leva o XML autorizado da NF-e à entrega do pedido. A documentação pública só mostra a LEITURA das notas
// (GET /seller/v1/deliveries/{id}/invoices); o envio assumido aqui é POST no mesmo caminho com a chave e o XML em base64
// (confirmar com a conta de desenvolvedor e se falta o escopo de escrita de notas). A chave precisa estar no XML.
func (c *Conector) EnviarNFe(ctx context.Context, cr conector.Credencial, pedidoExtID, chave string, xml []byte) error {
	if err := conector.ConferirNFe(chave, xml); err != nil {
		return err
	}
	ped, err := c.pedidoBruto(ctx, cr, pedidoExtID)
	if err != nil {
		return err
	}
	if ped.Entrega.ID == "" {
		return &conector.ErrRegra{Codigo: "sem_envio", Msg: "Este pedido não tem entrega no Magalu; a nota não é enviada pela API."}
	}
	return c.enviar(ctx, cr, "POST", "/seller/v1/deliveries/"+url.PathEscape(string(ped.Entrega.ID))+"/invoices",
		map[string]any{"access_key": chave, "xml": base64.StdEncoding.EncodeToString(xml)})
}
