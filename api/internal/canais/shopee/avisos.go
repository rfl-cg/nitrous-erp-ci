package shopee

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/canais"
	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/br"
	psegredo "nitrous/api/internal/platform/segredo"
)

// Códigos de push da Shopee que o conector trata (https://open.shopee.com/push-mechanism/, confirmar): 3 = mudança de status do
// pedido e 4 = número de rastreio do pedido. Os demais (produto, reserva de estoque, devolução…) são ignorados.
const (
	pushStatusPedido = 3
	pushRastreio     = 4

	// toleranciaPush é a diferença máxima entre o carimbo do push e a hora do servidor (como o aviso do Mercado Pago):
	// um push assinado e antigo, repetido por quem o capturou, é recusado.
	toleranciaPush = 10 * time.Minute
)

// AssinaturaPush calcula o cabeçalho Authorization de um push: HMAC-SHA256(chave, url + "|" + corpo) em hexadecimal.
func AssinaturaPush(chave, urlPush string, corpo []byte) string {
	return psegredo.HMACHex([]byte(chave), []byte(urlPush), []byte("|"), corpo)
}

// LerAviso confere a assinatura do push EM TEMPO CONSTANTE e devolve os avisos. Sem PushURL configurada nenhum push é aceito
// (não há como conferir). Nada do corpo é confiado além de «qual loja» e «qual pedido»: o service sempre busca o pedido na Shopee.
func (c *Conector) LerAviso(corpo []byte, cab http.Header) ([]conector.Aviso, error) {
	if c.cfg.PushURL == "" || c.cfg.PushKey == "" {
		return nil, conector.ErrAvisoInvalido
	}
	if !psegredo.HMACHexIgual([]byte(c.cfg.PushKey), strings.TrimSpace(cab.Get("Authorization")), []byte(c.cfg.PushURL), []byte("|"), corpo) {
		return nil, conector.ErrAvisoInvalido
	}
	var n struct {
		Codigo int    `json:"code"`
		Loja   idFlex `json:"shop_id"`
		Hora   int64  `json:"timestamp"`
		Dados  struct {
			SN         string `json:"ordersn"`
			Status     string `json:"status"`
			Atualizado int64  `json:"update_time"`
		} `json:"data"`
	}
	if err := json.Unmarshal(corpo, &n); err != nil || !br.SoDigitos(string(n.Loja)) {
		return nil, conector.ErrAvisoInvalido
	}
	if n.Codigo != pushStatusPedido && n.Codigo != pushRastreio {
		return nil, nil
	}
	if !conector.IDSeguro(n.Dados.SN) {
		return nil, nil
	}
	if d := c.agora().Sub(time.Unix(n.Hora, 0)); n.Hora <= 0 || d > toleranciaPush || d < -toleranciaPush {
		return nil, conector.ErrAvisoInvalido
	}
	chave := "shopee:" + string(n.Loja) + ":" + n.Dados.SN + ":" + strconv.Itoa(n.Codigo) + ":" + strings.ToUpper(n.Dados.Status) + ":" + strconv.FormatInt(max(n.Dados.Atualizado, n.Hora), 10)
	return []conector.Aviso{{ExtContaID: string(n.Loja), Topico: canais.TopicoPedidos, Recurso: n.Dados.SN, ChaveDedupe: chave}}, nil
}
