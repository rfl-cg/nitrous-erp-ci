package vendas

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// SEG-22: a etapa vira parte do nome de coluna (situacao_<etapa>_id) em trocarSituacao; um valor hostil é recusado antes do SQL.
func TestTrocarSituacaoRecusaEtapaHostil(t *testing.T) {
	s := &Service{} // sem banco: a recusa acontece antes de qualquer acesso
	for _, etapa := range []string{"x; DROP TABLE pedidos", "orcamento_id = 1, tenant_id", "", "Venda"} {
		_, err := s.trocarSituacao(context.Background(), etapa, uuid.New(), uuid.New(), "", nil, nil)
		if err == nil || !strings.Contains(err.Error(), "etapa") && !strings.Contains(strings.ToLower(err.Error()), "orcamento") {
			t.Errorf("etapa %q: erro = %v, quer recusa de etapa inválida", etapa, err)
		}
	}
}
