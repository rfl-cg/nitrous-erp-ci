// Package rotas é o módulo LX-05: rotas de visita dos vendedores de campo, âncora (ponto) dos clientes, check-in por GPS e o
// acompanhamento do gestor. HTTP (Huma) e MCP chamam o mesmo Service. Mapas gratuitos (Nominatim e OSRM, endereços configuráveis).
//
// Privacidade: da posição do vendedor se guarda só o ponto do check-in, por 12 meses; nunca o trajeto (decisão de 29/11/2026).
package rotas

import (
	"math"
	"sort"
)

// Ponto é uma coordenada em graus.
type Ponto struct{ Lat, Lng float64 }

const raioTerraM = 6371000.0

// DistanciaM é a distância em metros, em linha reta, entre dois pontos (haversine).
func DistanciaM(a, b Ponto) float64 {
	rad := math.Pi / 180
	dLat, dLng := (b.Lat-a.Lat)*rad, (b.Lng-a.Lng)*rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * raioTerraM * math.Asin(math.Min(1, math.Sqrt(h)))
}

func (p Ponto) valido() bool {
	return p.Lat >= -90 && p.Lat <= 90 && p.Lng >= -180 && p.Lng <= 180 && !(p.Lat == 0 && p.Lng == 0)
}

// ordemPorProximidade é o plano B quando o OSRM não responde: parte do primeiro ponto e vai sempre ao mais próximo ainda não visitado.
// Devolve os índices na nova ordem e uma estimativa de km (linha reta × 1,3, uma folga para o desenho das ruas) e de minutos (30 km/h).
func ordemPorProximidade(pontos []Ponto) (ordem []int, km float64, min int) {
	n := len(pontos)
	if n == 0 {
		return []int{}, 0, 0
	}
	usado := make([]bool, n)
	ordem = []int{0}
	usado[0] = true
	total := 0.0
	for len(ordem) < n {
		atual := pontos[ordem[len(ordem)-1]]
		melhor, dm := -1, math.MaxFloat64
		for i := range pontos {
			if usado[i] {
				continue
			}
			if d := DistanciaM(atual, pontos[i]); d < dm {
				melhor, dm = i, d
			}
		}
		usado[melhor] = true
		ordem = append(ordem, melhor)
		total += dm
	}
	km = math.Round(total*1.3/100) / 10
	min = int(math.Round(km / 30 * 60))
	return ordem, km, min
}

// distanciaDaOrdem soma, em km (linha reta × 1,3), o caminho percorrendo os pontos na ordem dada.
func distanciaDaOrdem(pontos []Ponto, ordem []int) float64 {
	total := 0.0
	for i := 1; i < len(ordem); i++ {
		total += DistanciaM(pontos[ordem[i-1]], pontos[ordem[i]])
	}
	return math.Round(total*1.3/100) / 10
}

func ordenadosPor(n int, chave func(i int) int) []int {
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return chave(idx[a]) < chave(idx[b]) })
	return idx
}

// trechosDaOrdem estima as pernas de uma rota (linha reta × 1,3 e 30 km/h) quando o serviço de rotas não as devolve.
func trechosDaOrdem(pontos []Ponto, ordem []int) []Trecho {
	out := make([]Trecho, 0, len(ordem))
	for i := 1; i < len(ordem); i++ {
		km := DistanciaM(pontos[ordem[i-1]], pontos[ordem[i]]) * 1.3 / 1000
		out = append(out, Trecho{Km: km, Minutos: km / 30 * 60})
	}
	return out
}
