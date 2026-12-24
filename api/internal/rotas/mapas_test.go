package rotas

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/platform/db/dbtest"
)

// Nenhum teste fala com o OpenStreetMap de verdade: o Nominatim e o OSRM são servidores de mentira.

func TestDistanciaHaversine(t *testing.T) {
	a := Ponto{-12.9714, -38.5014}
	if d := DistanciaM(a, a); d != 0 {
		t.Fatalf("mesmo ponto: %v", d)
	}
	b := Ponto{a.Lat + 0.001, a.Lng} // 0,001° de latitude ≈ 111 m
	if d := DistanciaM(a, b); d < 110 || d > 112.5 {
		t.Fatalf("111 m esperados: %v", d)
	}
	if d := DistanciaM(Ponto{0, 0}, Ponto{0, 1}); d < 111000 || d > 111400 {
		t.Fatalf("1° no equador: %v", d)
	}
}

func TestOrdemPorProximidade(t *testing.T) {
	ps := []Ponto{{0, 0}, {0, 0.05}, {0, 0.01}, {0, 0.03}}
	ordem, km, _ := ordemPorProximidade(ps)
	esperado := []int{0, 2, 3, 1}
	for i := range esperado {
		if ordem[i] != esperado[i] {
			t.Fatalf("ordem %v", ordem)
		}
	}
	if km <= 0 {
		t.Fatalf("km %v", km)
	}
}

func TestOSMGeocodificaComAgenteEIntervalo(t *testing.T) {
	var chamadas atomic.Int32
	var agente, consulta string
	var instantes []time.Time
	var muInstantes sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agente, consulta = r.Header.Get("User-Agent"), r.URL.Query().Get("q")
		muInstantes.Lock()
		instantes = append(instantes, time.Now())
		muInstantes.Unlock()
		chamadas.Add(1)
		if strings.Contains(consulta, "Nada") {
			w.Write([]byte(`[]`))
			return
		}
		w.Write([]byte(`[{"lat":"-12.971400","lon":"-38.501400"}]`))
	}))
	defer srv.Close()
	o := NovoOSM(ConfigMapas{NominatimURL: srv.URL, UserAgent: "TesteNitrous/1.0"})
	o.intervalo = 150 * time.Millisecond
	ctx := context.Background()
	p, achou, err := o.Geocodificar(ctx, "Rua das Acácias, 120, Centro, Salvador, BA, Brasil")
	if err != nil || !achou || p.Lat != -12.9714 || p.Lng != -38.5014 {
		t.Fatalf("achou: %v %v %v", p, achou, err)
	}
	if agente != "TesteNitrous/1.0" || !strings.Contains(consulta, "Acácias") {
		t.Fatalf("agente %q consulta %q", agente, consulta)
	}
	if _, achou, err = o.Geocodificar(ctx, "Nada"); err != nil || achou {
		t.Fatalf("não achou: %v %v", achou, err)
	}
	if _, achou, _ = o.Geocodificar(ctx, "  "); achou || chamadas.Load() != 2 {
		t.Fatalf("endereço vazio não consulta (chamadas %d)", chamadas.Load())
	}
	// as consultas respeitam o intervalo mínimo, mesmo disparadas ao mesmo tempo
	for i := 0; i < 3; i++ {
		go o.Geocodificar(ctx, "Rua B")
	}
	dbtest.Esperar(t, func() bool { return chamadas.Load() >= 5 }, 5*time.Second, func() string { return fmt.Sprintf("consultas: %d de 5", chamadas.Load()) }, 20*time.Millisecond)
	muInstantes.Lock()
	defer muInstantes.Unlock()
	if len(instantes) != 5 {
		t.Fatalf("consultas: %d", len(instantes))
	}
	// O limitador reserva uma vaga a cada intervalo, então as 5 consultas ocupam 4 intervalos (600 ms).
	// Medir o total, e não cada vão, tolera o atraso do agendador numa consulta isolada (máquina carregada),
	// e continua pegando consultas coladas: sem limitador, as 3 simultâneas chegariam juntas.
	if d := instantes[4].Sub(instantes[0]); d < 4*o.intervalo-100*time.Millisecond {
		t.Fatalf("consultas coladas (%v entre a primeira e a última)", d)
	}
	// o agente padrão não leva dado pessoal
	if p := NovoOSM(ConfigMapas{}); strings.Contains(p.agente, "@") || p.agente == "" {
		t.Fatalf("agente padrão: %q", p.agente)
	}
}

func TestOSMOtimizaPeloOSRMComPlanoB(t *testing.T) {
	ok := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ok {
			http.Error(w, "fora", http.StatusBadGateway)
			return
		}
		if !strings.Contains(r.URL.RawQuery, "source=first") || !strings.HasPrefix(r.URL.Path, "/trip/v1/driving/") {
			t.Errorf("consulta inesperada: %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		// o OSRM manda, para cada ponto de entrada, a posição dele na viagem: entrada 0 → 0, 1 → 2, 2 → 1
		w.Write([]byte(`{"code":"Ok","waypoints":[{"waypoint_index":0},{"waypoint_index":2},{"waypoint_index":1}],"trips":[{"distance":12340,"duration":1500}]}`))
	}))
	defer srv.Close()
	o := NovoOSM(ConfigMapas{OSRMURL: srv.URL})
	ps := []Ponto{{0, 0}, {0, 0.05}, {0, 0.01}}
	r, err := o.Otimizar(context.Background(), ps)
	if err != nil || r.Provedor != "osrm" || r.Ordem[0] != 0 || r.Ordem[1] != 2 || r.Ordem[2] != 1 || r.Km != 12.3 || r.Minutos != 25 {
		t.Fatalf("osrm: %+v %v", r, err)
	}
	ok = false // o serviço caiu: o plano B (o mais perto) responde
	r, err = o.Otimizar(context.Background(), ps)
	if err != nil || r.Provedor != "proximidade" || r.Ordem[0] != 0 || r.Ordem[1] != 2 || r.Ordem[2] != 1 {
		t.Fatalf("plano B: %+v %v", r, err)
	}
	// com mais pontos do que o serviço público aceita, nem pergunta
	muitos := make([]Ponto, maxOSRM+1)
	for i := range muitos {
		muitos[i] = Ponto{0, float64(i) / 1000}
	}
	ok = true
	if r, _ = o.Otimizar(context.Background(), muitos); r.Provedor != "proximidade" {
		t.Fatalf("acima do limite: %s", r.Provedor)
	}
}

func TestNovosMapasFalsoNaoUsaRede(t *testing.T) {
	m, tiles := NovosMapas(ConfigMapas{Falso: true})
	if _, ok := m.(*Falso); !ok || !strings.Contains(tiles, "{z}/{x}/{y}") {
		t.Fatalf("%T %s", m, tiles)
	}
	f := m.(*Falso)
	a, ok1, _ := f.Geocodificar(context.Background(), "Rua X, Salvador")
	b, ok2, _ := f.Geocodificar(context.Background(), "Rua X, Salvador")
	if !ok1 || !ok2 || a != b || !a.valido() {
		t.Fatalf("deveria ser determinístico: %v %v", a, b)
	}
}

func TestOSMOtimizaDevolveAsPernasDaRota(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":"Ok","waypoints":[{"waypoint_index":0},{"waypoint_index":2},{"waypoint_index":1}],"trips":[{"distance":12340,"duration":1500,"legs":[{"distance":4000,"duration":600},{"distance":8340,"duration":900}]}]}`))
	}))
	defer srv.Close()
	o := NovoOSM(ConfigMapas{OSRMURL: srv.URL})
	r, err := o.Otimizar(context.Background(), []Ponto{{0, 0}, {0, 0.05}, {0, 0.01}})
	if err != nil || len(r.Trechos) != 2 || r.Trechos[0].Km != 4 || r.Trechos[0].Minutos != 10 || r.Trechos[1].Minutos != 15 {
		t.Fatalf("pernas do osrm: %+v %v", r, err)
	}
	// no plano B (linha reta × 1,3, 30 km/h) as pernas somam o mesmo caminho
	ps := []Ponto{{0, 0}, {0, 0.05}, {0, 0.01}, {0, 0.03}}
	ordem, _, _ := ordemPorProximidade(ps)
	tr := trechosDaOrdem(ps, ordem)
	if len(tr) != 3 || tr[0].Km <= 0 || tr[0].Minutos <= 0 {
		t.Fatalf("pernas do plano B: %+v", tr)
	}
}
