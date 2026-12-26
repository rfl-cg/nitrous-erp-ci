package shopify

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"nitrous/api/internal/canais"
	"nitrous/api/internal/canais/conector"
	psegredo "nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/token"
)

// AssinaturaAviso calcula o cabeçalho X-Shopify-Hmac-SHA256: base64(HMAC-SHA256(segredo do aplicativo, corpo bruto)).
func AssinaturaAviso(segredo string, corpo []byte) string {
	return base64.StdEncoding.EncodeToString(psegredo.HMAC([]byte(segredo), corpo))
}

// idLivre lê um id que a Shopify manda como número ou texto, sem perder dígitos (os ids de pedido passam de 2^53).
type idLivre = conector.IDFlex

// LerAviso confere a assinatura EM TEMPO CONSTANTE e devolve os avisos. Nada do corpo é confiado além de «qual loja» e «qual pedido»: o
// service sempre busca o pedido na Shopify. Os tópicos de outros recursos são aceitos e ignorados; os de privacidade (customers/redact,
// customers/data_request, shop/redact) e a desinstalação (app/uninstalled) viram avisos próprios que o service trata (canais/privacidade.go).
// A loja vem do corpo nos avisos de privacidade e do cabeçalho X-Shopify-Shop-Domain nos de pedido (o corpo do pedido não a traz); o
// cabeçalho não é assinado, mas só serve para escolher onde buscar o pedido, e a busca usa o token da conta.
func (c *Conector) LerAviso(corpo []byte, cab http.Header) ([]conector.Aviso, error) {
	recebida, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cab.Get(cabecalhoHMAC)))
	if err != nil || len(recebida) != sha256.Size {
		return nil, conector.ErrAvisoInvalido
	}
	esperada, _ := base64.StdEncoding.DecodeString(AssinaturaAviso(c.cfg.ClientSecret, corpo))
	if !hmac.Equal(recebida, esperada) {
		return nil, conector.ErrAvisoInvalido
	}
	var n struct {
		ID          idLivre `json:"id"`
		ShopDominio string  `json:"shop_domain"`
		Cliente     struct {
			ID    idLivre `json:"id"`
			Email string  `json:"email"`
		} `json:"customer"`
		Solicitacao struct {
			ID idLivre `json:"id"`
		} `json:"data_request"`
		Anonimizar []json.RawMessage `json:"orders_to_redact"`
		Pedidos    []json.RawMessage `json:"orders_requested"`
	}
	d := json.NewDecoder(bytes.NewReader(corpo))
	if err := d.Decode(&n); err != nil {
		return nil, conector.ErrAvisoInvalido
	}
	topico := strings.ToLower(strings.TrimSpace(cab.Get(cabecalhoTopico)))
	dominio := n.ShopDominio
	if dominio == "" {
		dominio = cab.Get(cabecalhoLoja)
	}
	loja, err := NormalizarLoja(dominio)
	if err != nil {
		return nil, conector.ErrAvisoInvalido
	}
	// A entrega repetida (a Shopify tenta 8 vezes em 4 horas) traz o mesmo X-Shopify-Webhook-Id: ele é a chave de dedupe.
	chave := ""
	if e := strings.TrimSpace(cab.Get(cabecalhoEntrega)); e != "" && len(e) <= 80 {
		chave = "shopify:" + loja + ":" + e
	}
	if chave == "" { // sem o id da entrega, o hash do corpo identifica a mesma mensagem repetida
		chave = "shopify:" + loja + ":" + topico + ":h:" + token.HashHexDe(corpo)[:32]
	}
	switch {
	case strings.HasPrefix(topico, "orders/"):
		if !conector.IDSeguro(string(n.ID)) {
			return nil, nil
		}
		return []conector.Aviso{{ExtContaID: loja, Topico: canais.TopicoPedidos, Recurso: string(n.ID), ChaveDedupe: chave}}, nil
	case topico == "app/uninstalled":
		return []conector.Aviso{{ExtContaID: loja, Topico: canais.TopicoDesinstalado, Recurso: "app", ChaveDedupe: chave}}, nil
	case topico == "shop/redact":
		return []conector.Aviso{{ExtContaID: loja, Topico: canais.TopicoLojaRedact, Recurso: "loja", ChaveDedupe: chave}}, nil
	case topico == "customers/redact" || topico == "customers/data_request":
		// o service lê o consumidor e os pedidos do corpo bruto (já assinado); aqui só dizemos qual consumidor e qual pedido de dados
		if n.Cliente.ID == "" && n.Cliente.Email == "" && n.Solicitacao.ID == "" && len(n.Anonimizar) == 0 && len(n.Pedidos) == 0 {
			return nil, conector.ErrAvisoInvalido
		}
		t := canais.TopicoClienteRedact
		if topico == "customers/data_request" {
			t = canais.TopicoClienteDados
		}
		recurso := conector.RecursoCliente(string(n.Cliente.ID), string(n.Solicitacao.ID), append(n.Anonimizar, n.Pedidos...))
		return []conector.Aviso{{ExtContaID: loja, Topico: t, Recurso: recurso, ChaveDedupe: chave}}, nil
	}
	return nil, nil
}
