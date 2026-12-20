package ml

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"

	"nitrous/api/internal/canais"
	"nitrous/api/internal/canais/conector"
)

var (
	rePedidoAviso   = regexp.MustCompile(`^/orders/([A-Za-z0-9_-]{1,40})$`)
	reAnuncioAviso  = regexp.MustCompile(`^/items/([A-Za-z0-9_-]{1,40})$`)
	rePerguntaAviso = regexp.MustCompile(`^/questions/([0-9]{1,20})$`)
	reMensagemAviso = regexp.MustCompile(`^/messages/([A-Za-z0-9_-]{1,64})$`)
)

// LerAviso lê a notificação do Mercado Livre. Ela não é assinada: o que se pode conferir é o formato e o application_id (tem
// de ser o do aplicativo do Nitrous). Nada do corpo é confiado para além de «quem» e «o quê»: o service busca o recurso no
// canal com o token da conta. Tópicos que o service não trata (shipments, payments…) e recursos de outro
// formato são ignorados (lista vazia, sem erro).
func (c *Conector) LerAviso(corpo []byte, _ http.Header) ([]conector.Aviso, error) {
	var n struct {
		ID       string `json:"_id"`
		Topico   string `json:"topic"`
		Recurso  string `json:"resource"`
		UserID   idFlex `json:"user_id"`
		AppID    idFlex `json:"application_id"`
		Tentativ int    `json:"attempts"`
	}
	if err := json.Unmarshal(corpo, &n); err != nil || n.Topico == "" || n.UserID == "" || n.AppID == "" {
		return nil, conector.ErrAvisoInvalido
	}
	if _, err := strconv.ParseInt(string(n.UserID), 10, 64); err != nil || string(n.AppID) != c.cfg.ClientID {
		return nil, conector.ErrAvisoInvalido
	}
	var topico string
	var m []string
	switch n.Topico {
	case "orders_v2", "orders":
		topico, m = canais.TopicoPedidos, rePedidoAviso.FindStringSubmatch(n.Recurso)
	case "items":
		topico, m = canais.TopicoAnuncios, reAnuncioAviso.FindStringSubmatch(n.Recurso)
	case "questions":
		topico, m = canais.TopicoPerguntas, rePerguntaAviso.FindStringSubmatch(n.Recurso)
	case "messages":
		topico, m = canais.TopicoMensagens, reMensagemAviso.FindStringSubmatch(n.Recurso)
	default:
		return nil, nil
	}
	if m == nil {
		return nil, nil
	}
	a := conector.Aviso{ExtContaID: string(n.UserID), Topico: topico, Recurso: m[1]}
	if n.ID != "" && len(n.ID) <= 100 {
		a.ChaveDedupe = "ml:" + string(n.UserID) + ":" + n.ID
	}
	return []conector.Aviso{a}, nil
}
