package ciclo

import (
	"testing"
	"time"
)

func TestIntervalosMedianaMedia(t *testing.T) {
	hoje := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	datas := func(d ...int) []time.Time {
		out := []time.Time{}
		for _, n := range d {
			out = append(out, hoje.AddDate(0, 0, -n))
		}
		return out
	}
	if iv := IntervalosDias(datas(10)); iv != nil {
		t.Fatalf("uma data: %v", iv)
	}
	if iv := IntervalosDias(datas(5, 5, 5)); iv != nil {
		t.Fatalf("mesmo dia: %v", iv)
	}
	iv := IntervalosDias(datas(200, 170, 140, 110, 20)) // desordem e compra fora do ritmo
	if len(iv) != 4 || Mediana(iv) != 30 || Media(iv) != 45 {
		t.Fatalf("irregular: %v mediana %v média %v", iv, Mediana(iv), Media(iv))
	}
	if m := Mediana(IntervalosDias(datas(100, 90, 60, 20))); m != 30 { // 10, 30, 40 → 30
		t.Fatalf("mediana ímpar: %v", m)
	}
	if m := Mediana(IntervalosDias(datas(30, 90, 60))); m != 30 {
		t.Fatalf("desordenado: %v", m)
	}
	if Mediana(nil) != 0 || Media(nil) != 0 {
		t.Fatal("sem intervalos")
	}
	if m := Mediana([]float64{10, 30}); m != 20 {
		t.Fatalf("mediana par: %v", m)
	}
}
