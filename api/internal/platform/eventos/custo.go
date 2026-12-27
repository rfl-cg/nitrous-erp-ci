package eventos

// custo-58: a carga de um fato de compra leva o total dela, que revela o custo a quem tem o campo oculto.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
)

// ChavesDeCusto são as chaves da carga do evento que revelam o custo: o total das compras e o valor dos pedidos de aprovação sobre elas.
func ChavesDeCusto(ctx context.Context, tx pgx.Tx, e EventoSistema) ([]string, error) {
	switch {
	case strings.HasPrefix(e.Tipo, "compra."):
		return []string{"total", "valor"}, nil
	case strings.HasPrefix(e.Tipo, "aprovacao."):
		var c struct {
			Tipo   string    `json:"tipo"`
			AlvoID uuid.UUID `json:"alvo_id"`
		}
		if err := json.Unmarshal(e.Carga, &c); err != nil {
			return []string{"valor"}, nil // sem saber o alvo, o valor não sai
		}
		compra := c.Tipo == "compra"
		if !compra {
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM compras WHERE id = $1)`, c.AlvoID).Scan(&compra); err != nil {
				return nil, err
			}
		}
		if compra {
			return []string{"valor"}, nil
		}
	}
	return nil, nil
}

// SemQuantiasNaCarga tira as quantias da frase de recusa do pedido de um agente, para quem não vê o custo: ela é gravada inteira.
func SemQuantiasNaCarga(tipo string, carga []byte) []byte {
	if !strings.HasPrefix(tipo, "mcp_pedido.") {
		return carga
	}
	return []byte(acesso.TextoSemQuantias(string(carga)))
}
