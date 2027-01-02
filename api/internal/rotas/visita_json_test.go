package rotas

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/db/dbtest"
)

func TestVisitaChecklistJSON(t *testing.T) {
	if _, err := scanVisita(dbtest.ComJSON(`{"privado":true}`)); err == nil || !strings.Contains(err.Error(), "visitas.checklist") || strings.Contains(err.Error(), "privado") {
		t.Fatalf("erro inesperado: %v", err)
	}
	if v, err := scanVisita(dbtest.ComJSON("[]")); err != nil || v.Checklist == nil {
		t.Fatalf("checklist vazio: %v, %v", v.Checklist, err)
	}
}
