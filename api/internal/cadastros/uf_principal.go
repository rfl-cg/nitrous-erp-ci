package cadastros

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/endereco"
)

// UFPrincipal devolve a UF do endereço principal da pessoa (ou do primeiro, se nenhum for o principal). Pessoa sem endereço
// devolve vazio, sem erro (o que as chamadas já tratavam); erro de banco volta ao chamador (ROB-51). Compartilhada pela
// antecipação parcial (UF do fornecedor) e pelo local de entrega da NF-e (UF do cliente).
func UFPrincipal(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID) (string, error) {
	e, _, err := endereco.Principal(ctx, tx, pessoa)
	return e.UF, err
}
