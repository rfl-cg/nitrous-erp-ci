package shopify

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"nitrous/api/internal/canais/conector"
)

// Limite proativo: o saldo do balde vem de cada resposta e se repõe com o tempo (restoreRate); só espera quando o custo não cabe.
func TestLimiteProativoPeloSaldoDoBalde(t *testing.T) {
	c, _ := Novo(Config{ClientID: "1", ClientSecret: "x"}, nil)
	var esperas []time.Duration
	c.dorme = func(_ context.Context, d time.Duration) error { esperas = append(esperas, d); return nil }
	agora := time.Unix(1_800_000_000, 0)
	c.agora = func() time.Time { return agora }
	loja := "a.myshopify.com"
	balde := func(disp float64) envelope {
		var e envelope
		e.Extensions.Custo.Balde.Maximo, e.Extensions.Custo.Balde.Disponivel, e.Extensions.Custo.Balde.Taxa = 1000, disp, 50
		return e
	}
	c.anotarBalde(loja, balde(900))
	if err := c.aguardar(context.Background(), loja, 500); err != nil || len(esperas) != 0 {
		t.Fatalf("saldo folgado não espera: %v %v", err, esperas)
	}
	c.anotarBalde(loja, balde(100))
	if err := c.aguardar(context.Background(), loja, 500); err != nil || len(esperas) != 1 || esperas[0] != 5*time.Second {
		t.Fatalf("faltam 400 pontos a 50 por segundo = 8 s, limitado a 5 s: %v %v", err, esperas)
	}
	if err := c.aguardar(context.Background(), loja, 150); err != nil || len(esperas) != 2 || esperas[1] != time.Second {
		t.Fatalf("faltam 50 pontos = 1 s: %v", esperas)
	}
	if err := c.aguardar(context.Background(), "outra.myshopify.com", 900); err != nil || len(esperas) != 2 {
		t.Fatalf("outra loja não espera: %v", esperas)
	}
	agora = agora.Add(10 * time.Second) // o balde se repôs
	if err := c.aguardar(context.Background(), loja, 500); err != nil || len(esperas) != 2 {
		t.Fatalf("depois da reposição não espera mais: %v", esperas)
	}
	// o THROTTLED espera o que falta para o custo pedido, no mínimo 1 s
	e := balde(100)
	e.Extensions.Custo.Pedido = 600
	if d := c.esperaDoBalde(loja, e); d != 10*time.Second {
		t.Fatalf("espera do THROTTLED: %v", d)
	}
	if d := c.esperaDoBalde(loja, balde(100)); d != time.Second {
		t.Fatalf("espera mínima: %v", d)
	}
}

func TestNormalizarLoja(t *testing.T) {
	ok := map[string]string{"Minha-Loja": "minha-loja.myshopify.com", "https://minha-loja.myshopify.com/admin": "minha-loja.myshopify.com", " a1.myshopify.com ": "a1.myshopify.com"}
	for in, quer := range ok {
		if got, err := NormalizarLoja(in); err != nil || got != quer {
			t.Fatalf("%q: %q %v", in, got, err)
		}
	}
	for _, ruim := range []string{"", "evil.com", "x.myshopify.com.evil.com", "-x.myshopify.com", "a b.myshopify.com", "loja.myshopify.com@evil.com", "https://evil.com/x.myshopify.com"} {
		if got, err := NormalizarLoja(ruim); err == nil {
			t.Fatalf("%q deveria ser recusado e deu %q", ruim, got)
		}
	}
}

// traduzir: só 402/423 são da Shopify; o resto sai igual ao dos outros conectores (conector.TraduzirStatus).
func TestTraduzirStatusDoContrato(t *testing.T) {
	lim := func() error { return limite(resposta{}) }
	for _, st := range []int{402, 423} {
		var reg *conector.ErrRegra
		if err := traduzir(resposta{status: st}); !errors.As(err, &reg) || reg.Codigo != "loja_bloqueada" || reg.Msg != "A loja da Shopify está suspensa ou bloqueada (confira o plano da loja)." {
			t.Fatalf("%d: %v", st, err)
		}
	}
	for _, st := range []int{200, 201, 302, 401, 403, 404, 400, 422, 429, 500, 503} {
		corpo := []byte(`{"errors":"motivo"}`)
		quer := conector.TraduzirStatus("Shopify", st, corpo, lim, "errors", "message")
		got := traduzir(resposta{status: st, corpo: corpo})
		if (quer == nil) != (got == nil) || (quer != nil && !reflect.DeepEqual(quer, got)) {
			t.Fatalf("%d: %v × %v", st, got, quer)
		}
	}
	var reg *conector.ErrRegra
	err := traduzir(resposta{status: 422, corpo: []byte(`{"errors":[{"message":"Preço inválido"}]}`)})
	if !errors.As(err, &reg) || reg.Codigo != "recusado" || reg.Msg != "A Shopify recusou: Preço inválido" {
		t.Fatalf("4xx com o motivo da loja: %v", err)
	}
	if err := traduzir(resposta{status: 404}); !errors.As(err, &reg) || reg.Codigo != "nao_encontrado" {
		t.Fatalf("404: %v", err)
	}
	var lm *conector.ErrLimite
	if err := traduzir(resposta{status: 429, cab: http.Header{"Retry-After": {"7"}}}); !errors.As(err, &lm) || lm.Espera != 7*time.Second {
		t.Fatalf("429: %v", err)
	}
}
