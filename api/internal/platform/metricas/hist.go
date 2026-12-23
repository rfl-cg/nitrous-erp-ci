package metricas

import "sync/atomic"

// Hist é um histograma de duração com contadores atômicos (sem trava no caminho quente). Limites em segundos, crescentes.
type Hist struct {
	limites []float64
	baldes  []atomic.Int64 // baldes[i] = observações cujo valor cai no intervalo (limites[i-1], limites[i]]; o último é «acima do maior»
	soma    atomic.Int64   // nanossegundos
	total   atomic.Int64
}

// NovoHist cria o histograma com os limites dados.
func NovoHist(limites ...float64) *Hist {
	return &Hist{limites: limites, baldes: make([]atomic.Int64, len(limites)+1)}
}

// Observar registra uma duração em nanossegundos.
func (h *Hist) Observar(ns int64) {
	s := float64(ns) / 1e9
	i := 0
	for i < len(h.limites) && s > h.limites[i] {
		i++
	}
	h.baldes[i].Add(1)
	h.soma.Add(ns)
	h.total.Add(1)
}

// Escrever emite o histograma acumulado.
func (h *Hist) Escrever(e *Escritor, nome, ajuda string, pares ...string) {
	acum := make([]int64, len(h.limites))
	var c int64
	for i := range h.limites {
		c += h.baldes[i].Load()
		acum[i] = c
	}
	e.Histograma(nome, ajuda, h.limites, acum, h.total.Load(), float64(h.soma.Load())/1e9, pares...)
}
