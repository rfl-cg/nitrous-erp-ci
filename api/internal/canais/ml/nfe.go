package ml

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"

	"nitrous/api/internal/canais/conector"
)

// Códigos de erro do envio da nota (docs do Mercado Livre «Importar nota fiscal») em português para o vendedor.
var errosNFe = map[string]string{
	"duplicated_fiscal_key":           "Esta nota fiscal já foi enviada ao Mercado Livre para outro envio.",
	"wrong_invoice_date":              "A data da nota é anterior à data da venda; o Mercado Livre não aceita.",
	"invalid_nfe_cstat":               "A nota não está autorizada pela Sefaz; o Mercado Livre só aceita nota autorizada.",
	"shipment_invoice_already_saved":  "O envio já tem uma nota fiscal registrada no Mercado Livre.",
	"invoice_pending":                 "O envio não está aguardando nota fiscal no Mercado Livre.",
	"shipment_not_in_invoice_pending": "O envio não está aguardando nota fiscal no Mercado Livre.",
}

// EnviarNFe leva o XML autorizado da NF-e ao envio do pedido (POST /shipments/{id}/invoice_data?siteId=MLB). O Mercado Livre
// lê a chave de dentro do XML; por isso a chave informada precisa estar nele. Pedido sem envio do Mercado Envios não aceita a
// nota por esta rota (ErrRegra). O envio precisa estar em invoice_pending e a nota autorizada na Sefaz.
func (c *Conector) EnviarNFe(ctx context.Context, cr conector.Credencial, pedidoExtID, chave string, xml []byte) error {
	if err := conector.ConferirNFe(chave, xml); err != nil {
		return err
	}
	ped, err := c.pedidoBruto(ctx, cr, pedidoExtID)
	if err != nil {
		return err
	}
	envio := string(ped.Shipping.ID)
	if envio == "" {
		return &conector.ErrRegra{Codigo: "sem_envio", Msg: "Este pedido não tem envio pelo Mercado Envios; a nota não é enviada pela API."}
	}
	corpo := xml
	if !bytes.HasPrefix(bytes.TrimSpace(corpo), []byte("<?xml")) {
		corpo = append([]byte(`<?xml version="1.0" encoding="UTF-8"?>`), bytes.TrimSpace(corpo)...)
	}
	r, err := c.fazer(ctx, http.MethodPost, c.api+"/shipments/"+url.PathEscape(envio)+"/invoice_data?"+url.Values{"siteId": {"MLB"}}.Encode(), cr.Acesso, "application/xml", corpo)
	if err != nil {
		return err
	}
	if e := traduzir(r); e != nil {
		if regra, ok := conector.Regra(e); ok {
			raw := strings.ToLower(string(r.corpo))
			for cod, msg := range errosNFe {
				if strings.Contains(raw, cod) {
					return &conector.ErrRegra{Codigo: cod, Msg: msg}
				}
			}
			return regra
		}
		return e
	}
	return nil
}
