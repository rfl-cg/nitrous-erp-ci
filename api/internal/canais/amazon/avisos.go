package amazon

import (
	"net/http"

	"nitrous/api/internal/canais/conector"
)

// LerAviso: a Amazon entrega notificações por fila (SQS) ou EventBridge, não por webhook HTTP, e esta etapa não as usa: os pedidos
// entram por consulta periódica. Todo aviso que chegar ao receptor público é recusado (nada é gravado). Quando as notificações
// entrarem (Notifications API, ORDER_STATUS_CHANGE), o consumo da fila vem aqui, sem tabela paralela.
func (c *Conector) LerAviso([]byte, http.Header) ([]conector.Aviso, error) {
	return nil, conector.ErrAvisoInvalido
}
