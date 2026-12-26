package entregas

// ENT-02: sugestão automática das cargas do dia. Função pura e determinística (mesma entrada, mesma saída): agrupa as vendas por
// região em N cargas. Primeiro a região pelo nome (cidade, depois bairro: um bairro nunca é partido); depois, havendo pontos guardados
// dos clientes, k-means sobre os bairros; sem pontos (ou poucos), varredura pela ordem cidade/bairro cortando em partes de tamanho parecido.

import (
	"math"
	"sort"
	"strings"
)

// Candidata é uma venda a agrupar. Lat e Lng vêm do ponto guardado do cliente, quando há.
type Candidata struct {
	Cidade, Bairro string
	Lat, Lng       *float64
}

type unidadeRegiao struct {
	cidade, bairro string
	membros        []int // índices das candidatas, na ordem original
	lat, lng       float64
	tem            bool
}

func chaveNome(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "￿" // sem cidade/bairro vai para o fim
	}
	return s
}

// AgruparRegioes devolve até n grupos de índices de cs (sem grupos vazios), os grupos pela ordem da primeira região de cada um e,
// dentro deles, as vendas por cidade, bairro e posição original.
func AgruparRegioes(cs []Candidata, n int) [][]int {
	if len(cs) == 0 || n < 1 {
		return nil
	}
	por := map[string]*unidadeRegiao{}
	var us []*unidadeRegiao
	for i, c := range cs {
		k := chaveNome(c.Cidade) + "|" + chaveNome(c.Bairro)
		u := por[k]
		if u == nil {
			u = &unidadeRegiao{cidade: chaveNome(c.Cidade), bairro: chaveNome(c.Bairro)}
			por[k] = u
			us = append(us, u)
		}
		u.membros = append(u.membros, i)
	}
	sort.SliceStable(us, func(a, b int) bool {
		if us[a].cidade != us[b].cidade {
			return us[a].cidade < us[b].cidade
		}
		return us[a].bairro < us[b].bairro
	})
	comPonto := 0
	for _, u := range us {
		var sl, sg float64
		var k int
		for _, i := range u.membros {
			if cs[i].Lat != nil && cs[i].Lng != nil {
				sl += *cs[i].Lat
				sg += *cs[i].Lng
				k++
			}
		}
		if k > 0 {
			u.lat, u.lng, u.tem = sl/float64(k), sg/float64(k), true
			comPonto++
		}
	}
	if n > len(us) {
		n = len(us)
	}
	var cluster []int // por unidade
	if n > 1 && comPonto >= n {
		cluster = kmeansRegioes(us, n)
	} else {
		cluster = varredura(us, n)
	}
	grupos := make([][]int, n)
	for ui, u := range us {
		grupos[cluster[ui]] = append(grupos[cluster[ui]], u.membros...)
	}
	// ordem dos grupos: pela primeira região; sem grupos vazios
	primeira := make([]int, n)
	for g := range primeira {
		primeira[g] = math.MaxInt
	}
	for ui := range us {
		if ui < primeira[cluster[ui]] {
			primeira[cluster[ui]] = ui
		}
	}
	ordem := make([]int, 0, n)
	for g := 0; g < n; g++ {
		if len(grupos[g]) > 0 {
			ordem = append(ordem, g)
		}
	}
	sort.SliceStable(ordem, func(a, b int) bool { return primeira[ordem[a]] < primeira[ordem[b]] })
	out := make([][]int, 0, len(ordem))
	for _, g := range ordem {
		out = append(out, grupos[g])
	}
	return out
}

// varredura corta as regiões, na ordem cidade/bairro, em n partes com quantidade de vendas parecida (a região inteira fica numa parte).
func varredura(us []*unidadeRegiao, n int) []int {
	total := 0
	for _, u := range us {
		total += len(u.membros)
	}
	out := make([]int, len(us))
	antes := 0
	for i, u := range us {
		meio := float64(antes) + float64(len(u.membros))/2
		g := int(meio * float64(n) / float64(total))
		if g >= n {
			g = n - 1
		}
		out[i] = g
		antes += len(u.membros)
	}
	return out
}

func distancia2(a, b *unidadeRegiao, cosLat float64) float64 {
	dx := (a.lng - b.lng) * cosLat
	dy := a.lat - b.lat
	return dx*dx + dy*dy
}

// kmeansRegioes agrupa as regiões com ponto por proximidade (centros iniciais: a região com mais vendas e, em seguida, a mais distante
// dos centros já escolhidos); as regiões sem ponto vão para o grupo da região vizinha mais próxima na ordem cidade/bairro (da mesma cidade, se houver).
func kmeansRegioes(us []*unidadeRegiao, n int) []int {
	var idx []int // regiões com ponto
	var somaLat float64
	for i, u := range us {
		if u.tem {
			idx = append(idx, i)
			somaLat += u.lat
		}
	}
	cosLat := math.Cos(somaLat / float64(len(idx)) * math.Pi / 180)
	peso := func(i int) float64 { return float64(len(us[i].membros)) }
	centros := make([]unidadeRegiao, 0, n)
	primeiro := idx[0]
	for _, i := range idx {
		if peso(i) > peso(primeiro) {
			primeiro = i
		}
	}
	centros = append(centros, unidadeRegiao{lat: us[primeiro].lat, lng: us[primeiro].lng})
	for len(centros) < n {
		melhor, md := -1, -1.0
		for _, i := range idx {
			d := math.MaxFloat64
			for c := range centros {
				d = math.Min(d, distancia2(us[i], &centros[c], cosLat))
			}
			if d > md {
				melhor, md = i, d
			}
		}
		centros = append(centros, unidadeRegiao{lat: us[melhor].lat, lng: us[melhor].lng})
	}
	cl := make([]int, len(us))
	for i := range cl {
		cl[i] = -1
	}
	for it := 0; it < 30; it++ {
		mudou := false
		for _, i := range idx {
			melhor, md := 0, math.MaxFloat64
			for c := range centros {
				if d := distancia2(us[i], &centros[c], cosLat); d < md {
					melhor, md = c, d
				}
			}
			if cl[i] != melhor {
				cl[i], mudou = melhor, true
			}
		}
		if !mudou {
			break
		}
		soma := make([]struct{ lat, lng, p float64 }, n)
		for _, i := range idx {
			s := &soma[cl[i]]
			s.lat += us[i].lat * peso(i)
			s.lng += us[i].lng * peso(i)
			s.p += peso(i)
		}
		for c := range centros {
			if soma[c].p > 0 {
				centros[c].lat, centros[c].lng = soma[c].lat/soma[c].p, soma[c].lng/soma[c].p
			}
		}
	}
	// regiões sem ponto: a vizinha com grupo mais próxima na ordem (mesma cidade primeiro)
	for i, u := range us {
		if cl[i] >= 0 {
			continue
		}
		achou := -1
		for d := 1; d < len(us) && achou < 0; d++ {
			for _, j := range []int{i - d, i + d} {
				if j >= 0 && j < len(us) && cl[j] >= 0 && us[j].cidade == u.cidade {
					achou = cl[j]
					break
				}
			}
		}
		for d := 1; d < len(us) && achou < 0; d++ {
			for _, j := range []int{i - d, i + d} {
				if j >= 0 && j < len(us) && cl[j] >= 0 {
					achou = cl[j]
					break
				}
			}
		}
		cl[i] = achou
	}
	return cl
}
