// Package ciclo calcula o ritmo de compra a partir de datas: os intervalos em dias entre compras de dias diferentes, a mediana
// e a média deles. É a conta única da carteira em risco (relatorios/carteira_risco.go, mediana por cliente) e da sugestão de
// pedido do CRM de campo (rotas/crm2_sugestao.go, média por item): quem precisa de «ciclo» usa estas funções.
package ciclo

import (
	"math"
	"sort"
	"time"
)

// IntervalosDias devolve, em ordem cronológica, os dias entre cada par de datas consecutivas. Várias datas no mesmo dia
// contam uma vez; a ordem de entrada não importa. Menos de duas datas diferentes não têm intervalo.
func IntervalosDias(datas []time.Time) []float64 {
	dias := make([]int64, 0, len(datas))
	vistos := map[int64]bool{}
	for _, d := range datas {
		n := d.Unix() / 86400
		if !vistos[n] {
			vistos[n] = true
			dias = append(dias, n)
		}
	}
	if len(dias) < 2 {
		return nil
	}
	sort.Slice(dias, func(i, j int) bool { return dias[i] < dias[j] })
	out := make([]float64, len(dias)-1)
	for i := 1; i < len(dias); i++ {
		out[i-1] = float64(dias[i] - dias[i-1])
	}
	return out
}

// Mediana é a mediana dos intervalos (a média dos dois do meio, se forem pares); 0 sem intervalos.
func Mediana(iv []float64) float64 {
	if len(iv) == 0 {
		return 0
	}
	c := append([]float64(nil), iv...)
	sort.Float64s(c)
	if len(c)%2 == 0 {
		return (c[len(c)/2-1] + c[len(c)/2]) / 2
	}
	return c[len(c)/2]
}

// Media é a média dos intervalos, arredondada ao dia (como o ciclo por item do CRM); 0 sem intervalos.
func Media(iv []float64) float64 {
	if len(iv) == 0 {
		return 0
	}
	t := 0.0
	for _, v := range iv {
		t += v
	}
	return math.Round(t / float64(len(iv)))
}
