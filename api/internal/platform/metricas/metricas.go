// Package metricas expõe as métricas do processo em /metrics no formato de texto do Prometheus (PERM-31, permissoes-v2.md §28).
//
// Regras: nenhum rótulo de pessoa, empresa ou valor (só códigos de conjunto pequeno e fechado); o ponto de coleta fica DESLIGADO (404) enquanto
// NITROUS_METRICAS_TOKEN não existir, e com ele só responde a quem manda o token em «Authorization: Bearer». Quem tem métrica registra um
// coletor com Registrar; o coletor escreve com o Escritor na hora da coleta (nada é calculado fora dela, salvo contadores atômicos).
package metricas

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// Escritor monta o texto da coleta.
type Escritor struct {
	sb     strings.Builder
	nomes  map[string]bool
	ultimo string
}

func (e *Escritor) cabecalho(nome, ajuda, tipo string) {
	if e.nomes == nil {
		e.nomes = map[string]bool{}
	}
	if e.nomes[nome] {
		return
	}
	e.nomes[nome] = true
	fmt.Fprintf(&e.sb, "# HELP %s %s\n# TYPE %s %s\n", nome, ajuda, nome, tipo)
}

func rotulos(pares []string) string {
	if len(pares) == 0 {
		return ""
	}
	partes := make([]string, 0, len(pares)/2)
	for i := 0; i+1 < len(pares); i += 2 {
		partes = append(partes, fmt.Sprintf(`%s=%q`, pares[i], pares[i+1]))
	}
	return "{" + strings.Join(partes, ",") + "}"
}

// Contador escreve uma amostra de contador (pares = nome, valor, nome, valor…).
func (e *Escritor) Contador(nome, ajuda string, valor float64, pares ...string) {
	e.cabecalho(nome, ajuda, "counter")
	fmt.Fprintf(&e.sb, "%s%s %g\n", nome, rotulos(pares), valor)
}

// Medidor escreve uma amostra de medidor.
func (e *Escritor) Medidor(nome, ajuda string, valor float64, pares ...string) {
	e.cabecalho(nome, ajuda, "gauge")
	fmt.Fprintf(&e.sb, "%s%s %g\n", nome, rotulos(pares), valor)
}

// Histograma escreve um histograma: limites em segundos (crescentes), acumulados[i] = observações ≤ limites[i], total e soma em segundos.
func (e *Escritor) Histograma(nome, ajuda string, limites []float64, acumulados []int64, total int64, soma float64, pares ...string) {
	e.cabecalho(nome, ajuda, "histogram")
	for i, l := range limites {
		fmt.Fprintf(&e.sb, "%s_bucket%s %d\n", nome, rotulos(append(append([]string{}, pares...), "le", fmt.Sprintf("%g", l))), acumulados[i])
	}
	fmt.Fprintf(&e.sb, "%s_bucket%s %d\n", nome, rotulos(append(append([]string{}, pares...), "le", "+Inf")), total)
	fmt.Fprintf(&e.sb, "%s_sum%s %g\n%s_count%s %d\n", nome, rotulos(pares), soma, nome, rotulos(pares), total)
}

// Texto devolve o que foi escrito.
func (e *Escritor) Texto() string { return e.sb.String() }

var (
	mu        sync.Mutex
	coletores = map[string]func(*Escritor){}
)

// Registrar liga um coletor sob um nome (registrar de novo com o mesmo nome troca: a montagem do app e os testes podem repetir).
func Registrar(nome string, f func(*Escritor)) {
	mu.Lock()
	defer mu.Unlock()
	if f == nil {
		delete(coletores, nome)
		return
	}
	coletores[nome] = f
}

// Coletar roda todos os coletores, em ordem de nome, e devolve o texto.
func Coletar() string {
	mu.Lock()
	nomes := make([]string, 0, len(coletores))
	for n := range coletores {
		nomes = append(nomes, n)
	}
	sort.Strings(nomes)
	fs := make([]func(*Escritor), len(nomes))
	for i, n := range nomes {
		fs[i] = coletores[n]
	}
	mu.Unlock()
	var e Escritor
	for _, f := range fs {
		f(&e)
	}
	return e.Texto()
}

// Handler é o /metrics: 404 sem token configurado (desligado), 401 sem o token certo, o texto com ele.
func Handler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token == "" {
			http.NotFound(w, r)
			return
		}
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, "Bearer ") || subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(h, "Bearer ")), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="metricas"`)
			http.Error(w, "não autorizado", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(Coletar()))
	})
}
