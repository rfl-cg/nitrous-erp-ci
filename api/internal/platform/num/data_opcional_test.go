package num

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/apperr"
)

func TestDatasOpcionais(t *testing.T) {
	f := apperr.Fields{}
	if DataMsg(f, "data", " ", false, "inválida") != nil || len(f) != 0 {
		t.Fatal(f)
	}
	if DataMsg(f, "data", "2026-02-29", false, "inválida") != nil || f["data"] != "inválida" {
		t.Fatal(f)
	}
	if DataOuNil("x") != nil || DiaCivilOuNil(time.Time{}) != nil {
		t.Fatal("data ausente")
	}
	t0 := time.Date(2026, 12, 31, 23, 0, 0, 0, time.FixedZone("BRT", -3*3600))
	d := DataOuNil(" 2026-12-31 ")
	if d == nil || !DiaCivilOuNil(t0).Equal(*d) {
		t.Fatal(d)
	}
}
