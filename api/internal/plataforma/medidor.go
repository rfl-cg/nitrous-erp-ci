package plataforma

import (
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Medidor conta as requisições da API em memória (uma instância só): total, erros 5xx e tempos por minuto, e por rota na última hora.
// Alimenta o CD-05. Não grava nada por requisição: o coletor do console esvazia a janela de 1 minuto na tabela plataforma_metricas.
type Medidor struct {
	mu        sync.Mutex
	janela    janela
	rotas     map[string]*rotaMedida
	desde     time.Time
	ultimaMin janela // última janela fechada (para a tela, enquanto a atual está pela metade)
}

type janela struct {
	reqs, erros5xx int
	durMs          []int32 // até maxAmostras por janela
}

type rotaMedida struct {
	reqs, erros int
	durMs       []int32
	desde       time.Time
}

const (
	maxAmostras     = 4000
	maxAmostrasRota = 300
	maxRotas        = 400
)

func NovoMedidor() *Medidor { return &Medidor{rotas: map[string]*rotaMedida{}, desde: time.Now()} }

// Middleware mede as rotas da API (/v1, /mcp e /oauth); a web estática e os health checks ficam de fora.
func (m *Medidor) Middleware(next http.Handler) http.Handler {
	if m == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if !strings.HasPrefix(p, "/v1/") && !strings.HasPrefix(p, "/mcp") && !strings.HasPrefix(p, "/oauth/") {
			next.ServeHTTP(w, r)
			return
		}
		ini := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		rota := p
		if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
			rota = rc.RoutePattern()
		}
		m.registrar(r.Method+" "+rota, ww.Status(), time.Since(ini))
	})
}

func (m *Medidor) registrar(rota string, status int, d time.Duration) {
	ms := int32(d.Milliseconds())
	erro := status >= 500 && status != 499
	m.mu.Lock()
	defer m.mu.Unlock()
	m.janela.reqs++
	if erro {
		m.janela.erros5xx++
	}
	if len(m.janela.durMs) < maxAmostras {
		m.janela.durMs = append(m.janela.durMs, ms)
	}
	rm := m.rotas[rota]
	if rm == nil {
		if len(m.rotas) >= maxRotas {
			return
		}
		rm = &rotaMedida{desde: time.Now()}
		m.rotas[rota] = rm
	}
	rm.reqs++
	if erro {
		rm.erros++
	}
	if len(rm.durMs) < maxAmostrasRota {
		rm.durMs = append(rm.durMs, ms)
	} else {
		rm.durMs[(rm.reqs)%maxAmostrasRota] = ms
	}
}

// AmostraMin é o resumo de uma janela fechada.
type AmostraMin struct {
	Reqs     int `json:"requisicoes"`
	Erros5xx int `json:"erros_5xx"`
	P50      int `json:"p50_ms"`
	P95      int `json:"p95_ms"`
}

func percentil(v []int32, p float64) int {
	if len(v) == 0 {
		return 0
	}
	c := append([]int32(nil), v...)
	sort.Slice(c, func(i, j int) bool { return c[i] < c[j] })
	i := int(float64(len(c)-1) * p)
	return int(c[i])
}

// Fechar devolve o resumo da janela atual e abre outra. O coletor chama a cada minuto.
func (m *Medidor) Fechar() AmostraMin {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := AmostraMin{Reqs: m.janela.reqs, Erros5xx: m.janela.erros5xx, P50: percentil(m.janela.durMs, .5), P95: percentil(m.janela.durMs, .95)}
	m.ultimaMin = m.janela
	m.janela = janela{}
	return a
}

// UltimaFechada é o resumo do último minuto fechado pelo coletor (zero antes do primeiro).
func (m *Medidor) UltimaFechada() AmostraMin {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.ultimaMin
	return AmostraMin{Reqs: u.reqs, Erros5xx: u.erros5xx, P50: percentil(u.durMs, .5), P95: percentil(u.durMs, .95)}
}

// Agora é o resumo da janela aberta (a tela mostra o que acontece neste minuto).
func (m *Medidor) Agora() AmostraMin {
	m.mu.Lock()
	defer m.mu.Unlock()
	return AmostraMin{Reqs: m.janela.reqs, Erros5xx: m.janela.erros5xx, P50: percentil(m.janela.durMs, .5), P95: percentil(m.janela.durMs, .95)}
}

type RotaLenta struct {
	Rota  string `json:"rota"`
	Reqs  int    `json:"requisicoes"`
	Erros int    `json:"erros_5xx"`
	P95Ms int    `json:"p95_ms"`
}

// RotasLentas devolve as n rotas de maior p95 desde que a API subiu (mínimo de 5 requisições para a rota entrar).
func (m *Medidor) RotasLentas(n int) []RotaLenta {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []RotaLenta{}
	for r, rm := range m.rotas {
		if rm.reqs < 5 {
			continue
		}
		out = append(out, RotaLenta{Rota: r, Reqs: rm.reqs, Erros: rm.erros, P95Ms: percentil(rm.durMs, .95)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].P95Ms > out[j].P95Ms })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func (m *Medidor) Desde() time.Time { m.mu.Lock(); defer m.mu.Unlock(); return m.desde }

// contadorReq é o apelido interno usado pelo Service.
type contadorReq = Medidor

func novoContadorReq() *contadorReq { return NovoMedidor() }

// ComMedidor troca o medidor do serviço pelo que já está no pipeline HTTP (criado antes das rotas).
func (s *Service) ComMedidor(m *Medidor) *Service {
	if m != nil {
		s.req = m
	}
	return s
}
