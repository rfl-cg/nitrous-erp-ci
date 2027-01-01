package nuvemshop

import (
	"encoding/json"
	"net/http"
	"strings"

	"nitrous/api/internal/canais"
	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/br"
	psegredo "nitrous/api/internal/platform/segredo"
)

// AssinaturaAviso calcula o cabeçalho x-linkedstore-hmac-sha256: HMAC-SHA256(segredo do aplicativo, corpo bruto) em hexadecimal.
func AssinaturaAviso(segredo string, corpo []byte) string {
	return psegredo.HMACHex([]byte(segredo), corpo)
}

// LerAviso confere a assinatura EM TEMPO CONSTANTE e devolve os avisos de pedido. Nada do corpo é confiado além de «qual loja» e «qual
// pedido»: o service sempre busca o pedido na Nuvemshop. Os avisos de outros recursos são aceitos e ignorados; os de privacidade (store/redact, customers/redact,
// customers/data_request) e a desinstalação viram avisos próprios que o service trata (canais/privacidade.go).
func (c *Conector) LerAviso(corpo []byte, cab http.Header) ([]conector.Aviso, error) {
	if !psegredo.HMACHexIgual([]byte(c.cfg.ClientSecret), strings.TrimSpace(cab.Get(cabecalhoHMAC)), corpo) {
		return nil, conector.ErrAvisoInvalido
	}
	var n struct {
		Loja   idFlex `json:"store_id"`
		Evento string `json:"event"`
		ID     idFlex `json:"id"`
	}
	if err := json.Unmarshal(corpo, &n); err != nil || !br.SoDigitos(string(n.Loja)) {
		return nil, conector.ErrAvisoInvalido
	}
	switch {
	case strings.HasPrefix(n.Evento, "order/"):
		if !conector.IDSeguro(string(n.ID)) {
			return nil, nil
		}
		// Sem chave de dedupe: a Nuvemshop repete a mesma mensagem e várias mudanças do mesmo pedido têm o mesmo corpo; o service junta
		// por loja, evento e pedido dentro do minuto e os pendentes do mesmo pedido viram uma busca só.
		return []conector.Aviso{{ExtContaID: string(n.Loja), Topico: canais.TopicoPedidos, Recurso: string(n.ID)}}, nil
	case n.Evento == "app/uninstalled":
		return []conector.Aviso{{ExtContaID: string(n.Loja), Topico: canais.TopicoDesinstalado, Recurso: "app", ChaveDedupe: ""}}, nil
	case n.Evento == "store/redact":
		return []conector.Aviso{{ExtContaID: string(n.Loja), Topico: canais.TopicoLojaRedact, Recurso: "loja", ChaveDedupe: ""}}, nil
	case n.Evento == "customers/redact" || n.Evento == "customers/data_request":
		// o service lê o consumidor e os pedidos do corpo bruto (já assinado); aqui só dizemos qual consumidor e qual pedido de dados
		var p struct {
			Cliente struct {
				ID idFlex `json:"id"`
			} `json:"customer"`
			Solicitacao struct {
				ID idFlex `json:"id"`
			} `json:"data_request"`
			Anonimizar []json.RawMessage `json:"orders_to_redact"`
			Pedidos    []json.RawMessage `json:"orders_requested"`
		}
		if json.Unmarshal(corpo, &p) != nil || (p.Cliente.ID == "" && p.Solicitacao.ID == "") {
			return nil, conector.ErrAvisoInvalido
		}
		topico := canais.TopicoClienteRedact
		if n.Evento == "customers/data_request" {
			topico = canais.TopicoClienteDados
		}
		recurso := conector.RecursoCliente(string(p.Cliente.ID), string(p.Solicitacao.ID), append(p.Anonimizar, p.Pedidos...))
		return []conector.Aviso{{ExtContaID: string(n.Loja), Topico: topico, Recurso: recurso, ChaveDedupe: "nuvemshop:" + string(n.Loja) + ":" + n.Evento + ":" + recurso}}, nil
	}
	return nil, nil
}
