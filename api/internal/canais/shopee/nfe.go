package shopee

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/url"

	"nitrous/api/internal/canais/conector"
)

// caminhoNota: envio do XML da NF-e do pedido (https://open.shopee.com/documents/v2/v2.order.upload_invoice_doc?module=94&type=1,
// confirmar o formato do envio e se o Brasil usa este caminho ou o de dados da nota).
const caminhoNota = "/api/v2/order/upload_invoice_doc"

// EnviarNFe leva o XML autorizado da NF-e ao pedido. A chave informada precisa estar no XML. A Shopee só aceita a nota enquanto o
// pedido espera por ela (INVOICE_PENDING); fora disso a recusa vem como ErrRegra com o motivo da Shopee.
func (c *Conector) EnviarNFe(ctx context.Context, cr conector.Credencial, pedidoExtID, chave string, xml []byte) error {
	if err := conector.ConferirNFe(chave, xml); err != nil {
		return err
	}
	if !conector.IDSeguro(pedidoExtID) {
		return &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "Pedido sem identificação na Shopee."}
	}
	var corpo bytes.Buffer
	mw := multipart.NewWriter(&corpo)
	_ = mw.WriteField("order_sn", pedidoExtID)
	fw, err := mw.CreateFormFile("file", "nfe-"+chave+".xml")
	if err != nil {
		return err
	}
	_, _ = fw.Write(xml)
	if err := mw.Close(); err != nil {
		return err
	}
	r, err := c.enviar(ctx, cr, http.MethodPost, caminhoNota, url.Values{}, mw.FormDataContentType(), corpo.Bytes())
	if err != nil {
		return err
	}
	return lerSaida(r, nil)
}
