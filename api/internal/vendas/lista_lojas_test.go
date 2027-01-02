package vendas

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/db"
)

// LOJAS-76: «todas» sem restrição também filtra pelas lojas da empresa; sem a condição, o índice (tenant_id, loja_id, data) não
// serve ao período, e a contagem, o resumo e a ordenação leem a tabela toda da empresa.
func TestCondicaoDasLojas(t *testing.T) {
	cs := db.NovasCondicoes("p.deleted_at IS NULL")
	condicaoDasLojas(cs, "todas", nil, false)
	if onde := strings.Join(cs.Onde, " AND "); !strings.Contains(onde, "p.loja_id = ANY(ARRAY(SELECT id FROM lojas))") {
		t.Fatalf("«todas» sem restrição não filtra por loja: %s", onde)
	}
}
