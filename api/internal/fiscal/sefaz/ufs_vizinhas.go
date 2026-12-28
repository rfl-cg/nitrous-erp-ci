package sefaz

import (
	"fmt"
	"slices"
	"sort"
)

// Vizinhança entre as UFs (fronteira terrestre), para o percurso do MDF-e: cada UF de infPercurso tem de ser limítrofe da anterior
// (MOC 3.00b, grupo infPercurso: o percurso é a sequência de UFs entre a de início e a final). Fonte: divisas dos estados (IBGE).
var ufsVizinhas = map[string][]string{
	"AC": {"AM", "RO"},
	"AL": {"BA", "PE", "SE"},
	"AM": {"AC", "MT", "PA", "RO", "RR"},
	"AP": {"PA"},
	"BA": {"AL", "ES", "GO", "MG", "PE", "PI", "SE", "TO"},
	"CE": {"PB", "PE", "PI", "RN"},
	"DF": {"GO", "MG"},
	"ES": {"BA", "MG", "RJ"},
	"GO": {"BA", "DF", "MG", "MS", "MT", "TO"},
	"MA": {"PA", "PI", "TO"},
	"MG": {"BA", "DF", "ES", "GO", "MS", "RJ", "SP"},
	"MS": {"GO", "MG", "MT", "PR", "SP"},
	"MT": {"AM", "GO", "MS", "PA", "RO", "TO"},
	"PA": {"AM", "AP", "MA", "MT", "RR", "TO"},
	"PB": {"CE", "PE", "RN"},
	"PE": {"AL", "BA", "CE", "PB", "PI"},
	"PI": {"BA", "CE", "MA", "PE", "TO"},
	"PR": {"MS", "SC", "SP"},
	"RJ": {"ES", "MG", "SP"},
	"RN": {"CE", "PB"},
	"RO": {"AC", "AM", "MT"},
	"RR": {"AM", "PA"},
	"RS": {"SC"},
	"SC": {"PR", "RS"},
	"SE": {"AL", "BA"},
	"SP": {"MG", "MS", "PR", "RJ"},
	"TO": {"BA", "GO", "MA", "MT", "PA", "PI"},
}

// UFsVizinhas diz se as duas UFs têm divisa.
func UFsVizinhas(a, b string) bool { return slices.Contains(ufsVizinhas[a], b) }

// caminhoUFs é o caminho mais curto (BFS) de a até b, incluindo as duas pontas; nil se não houver.
func caminhoUFs(a, b string) []string {
	if _, ok := ufsVizinhas[a]; !ok {
		return nil
	}
	if a == b {
		return []string{a}
	}
	ant := map[string]string{a: ""}
	fila := []string{a}
	for len(fila) > 0 {
		u := fila[0]
		fila = fila[1:]
		for _, v := range ufsVizinhas[u] {
			if _, vista := ant[v]; vista {
				continue
			}
			ant[v] = u
			if v == b {
				var cam []string
				for x := b; x != ""; x = ant[x] {
					cam = append([]string{x}, cam...)
				}
				return cam
			}
			fila = append(fila, v)
		}
	}
	return nil
}

// SugerirPercurso devolve as UFs de infPercurso (entre a inicial e a final) para sair de ini, passar pelas UFs das entregas e
// terminar em fim. Com fim vazio, termina na última UF visitada (a mais próxima por vez). O trajeto usa só UFs vizinhas.
func SugerirPercurso(ini, fim string, entregas []string) (percurso []string, ufFim string) {
	falta := map[string]bool{}
	for _, u := range entregas {
		if u != ini && u != fim {
			falta[u] = true
		}
	}
	atual := ini
	trilha := []string{ini}
	for len(falta) > 0 {
		var cand []string
		for u := range falta {
			cand = append(cand, u)
		}
		sort.Strings(cand)
		melhor, tam := "", 1<<30
		for _, u := range cand {
			if c := caminhoUFs(atual, u); c != nil && len(c) < tam {
				melhor, tam = u, len(c)
			}
		}
		if melhor == "" {
			break
		}
		trilha = append(trilha, caminhoUFs(atual, melhor)[1:]...)
		for _, u := range trilha {
			delete(falta, u)
		}
		atual = melhor
	}
	if fim == "" {
		fim = atual
	} else if c := caminhoUFs(atual, fim); c != nil {
		trilha = append(trilha, c[1:]...)
	}
	if len(trilha) > 0 && trilha[len(trilha)-1] == fim {
		trilha = trilha[:len(trilha)-1]
	}
	if len(trilha) > 0 {
		trilha = trilha[1:] // tira a UF inicial
	}
	return trilha, fim
}

// ValidarPercurso confere que a sequência UFIni, percurso, UFFim anda só por UFs vizinhas (sem repetir a UF seguida) e que as
// UFs das entregas fazem parte dela.
func ValidarPercurso(ini, fim string, percurso, entregas []string) error {
	seq := append(append([]string{ini}, percurso...), fim)
	for i := 1; i < len(seq); i++ {
		a, b := seq[i-1], seq[i]
		if a == b {
			if len(seq) == 2 {
				continue // viagem dentro de uma UF
			}
			return fmt.Errorf("percurso repete a UF %s em seguida", a)
		}
		if !UFsVizinhas(a, b) {
			return fmt.Errorf("percurso inválido: %s não faz divisa com %s; informe as UFs do caminho entre elas, em ordem", a, b)
		}
	}
	for _, u := range entregas {
		if !slices.Contains(seq, u) {
			return fmt.Errorf("a UF %s tem entrega e não está no percurso (%s)", u, joinUFs(seq))
		}
	}
	return nil
}

func joinUFs(s []string) string {
	out := ""
	for i, u := range s {
		if i > 0 {
			out += " → "
		}
		out += u
	}
	return out
}
