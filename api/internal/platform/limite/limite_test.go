package limite

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLimitadorJanelaDeslizante(t *testing.T) {
	agora := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	l := NovoLimitador(3, time.Minute)
	l.Agora = func() time.Time { return agora }
	for i := 0; i < 3; i++ {
		if _, ok := l.Permitir("a"); !ok {
			t.Fatalf("tentativa %d deveria passar", i)
		}
		agora = agora.Add(10 * time.Second)
	}
	retry, ok := l.Permitir("a")
	if ok || retry != 30*time.Second {
		t.Fatalf("4ª tentativa: ok=%v retry=%v (esperava bloqueio por 30s)", ok, retry)
	}
	if _, ok := l.Permitir("b"); !ok {
		t.Fatal("outra chave não pode ser afetada")
	}
	agora = agora.Add(31 * time.Second)
	if _, ok := l.Permitir("a"); !ok {
		t.Fatal("depois da janela a primeira tentativa vence e libera uma vaga")
	}
	l.Zerar("a")
	for i := 0; i < 3; i++ {
		if _, ok := l.Permitir("a"); !ok {
			t.Fatal("Zerar deveria liberar todas as tentativas")
		}
	}
}

func TestLimitadorVarreChavesVencidas(t *testing.T) {
	agora := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	l := NovoLimitador(1, time.Minute)
	l.Agora = func() time.Time { return agora }
	for _, k := range []string{"a", "b", "c"} {
		l.Permitir(k)
	}
	agora = agora.Add(2 * time.Minute)
	l.Permitir("d")
	if len(l.eventos) != 1 {
		t.Fatalf("esperava só a chave nova, tenho %d", len(l.eventos))
	}
}

func TestSemaforoEsperaComContexto(t *testing.T) {
	s := NovoSemaforo(1)
	libera, err := s.Adquirir(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.Adquirir(ctx); err == nil {
		t.Fatal("sem vaga e com o contexto vencido, deveria falhar")
	}
	libera()
	if _, err := s.Adquirir(context.Background()); err != nil {
		t.Fatal("com a vaga liberada, deveria passar")
	}
}

func TestIPMiddleware(t *testing.T) {
	h := IP(2, time.Minute, func(r *http.Request) string {
		if r.URL.Path == "/limitada" {
			return "g"
		}
		return ""
	})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	chama := func(path, addr string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for i := 0; i < 2; i++ {
		if w := chama("/limitada", "203.0.113.5:1234"); w.Code != 204 {
			t.Fatalf("tentativa %d: %d", i, w.Code)
		}
	}
	w := chama("/limitada", "203.0.113.5:9999")
	if w.Code != 429 || w.Header().Get("Retry-After") == "" || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("esperava 429 problem+json com Retry-After: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := chama("/limitada", "203.0.113.6:1"); w.Code != 204 {
		t.Fatal("outro IP não pode ser afetado")
	}
	if w := chama("/livre", "203.0.113.5:1"); w.Code != 204 {
		t.Fatal("rota fora dos grupos não é limitada")
	}
	// IPv6: endereços do mesmo /64 dividem o contador
	for i := 0; i < 2; i++ {
		chama("/limitada", "[2001:db8:1:2::1]:1")
	}
	if w := chama("/limitada", "[2001:db8:1:2:ffff::9]:1"); w.Code != 429 {
		t.Fatalf("mesmo /64 deveria dividir o contador: %d", w.Code)
	}
}

func TestLimitadorTetoDeChaves(t *testing.T) {
	agora := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	l := NovoLimitador(5, time.Hour)
	l.Agora = func() time.Time { return agora }
	l.Teto = 100
	for i := 0; i < 1000; i++ {
		l.Permitir(fmt.Sprintf("ip-%d", i))
		agora = agora.Add(time.Second)
		if n := l.Chaves(); n > 100 {
			t.Fatalf("passou do teto: %d", n)
		}
	}
	// as mais recentes ficam; as mais antigas saem
	if l.Restam("ip-999") != 4 {
		t.Fatal("a chave mais recente deveria continuar contada")
	}
	if l.Restam("ip-0") != 5 {
		t.Fatal("a chave mais antiga deveria ter saído")
	}
}

// Liberar duas vezes (a chamada explícita e a do defer) devolve uma vaga só: não trava no canal vazio nem tira a vaga de outro.
func TestSemaforoLiberaIdempotente(t *testing.T) {
	s := NovoSemaforo(1)
	libera, err := s.Adquirir(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	libera()
	outro, err := s.Adquirir(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	feito := make(chan struct{})
	go func() { libera(); close(feito) }()
	select {
	case <-feito:
	case <-time.After(2 * time.Second):
		t.Fatal("a segunda chamada de libera travou")
	}
	if len(s) != 1 {
		t.Fatalf("a segunda chamada de libera tirou a vaga de outro: ocupadas = %d", len(s))
	}
	outro()
}
