package canais

import (
	"context"
	"testing"
	"time"

	"nitrous/api/internal/canais/conector"
)

func limitadorComRelogio() (*Limitador, *time.Time) {
	agora := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	l := NovoLimitador()
	l.agora = func() time.Time { return agora }
	return l, &agora
}

func TestLimitadorBaldeDeFichas(t *testing.T) {
	l, agora := limitadorComRelogio()
	l.Configurar("ml", conector.Limite{Chamadas: 3, Janela: time.Second})
	for i := range 3 {
		if w := l.Reservar("ml"); w != 0 {
			t.Fatalf("a chamada %d deveria passar (rajada de uma janela): %v", i, w)
		}
	}
	w := l.Reservar("ml")
	if w <= 0 || w > time.Second {
		t.Fatalf("a quarta deveria esperar uma fração da janela: %v", w)
	}
	*agora = agora.Add(400 * time.Millisecond) // 3/s => 1,2 ficha
	if l.Reservar("ml") != 0 {
		t.Fatal("depois de 400ms deveria haver uma ficha")
	}
	if l.Reservar("ml") <= 0 {
		t.Fatal("só havia uma ficha")
	}
	// canal sem cota configurada passa sempre
	if l.Reservar("outro") != 0 {
		t.Fatal("canal desconhecido não é limitado")
	}
}

// A cota é do aplicativo: o 429 de uma conta faz o canal inteiro recuar, para todas as contas e empresas.
func TestLimitadorRecuoGlobalPorCanal(t *testing.T) {
	l, agora := limitadorComRelogio()
	l.Configurar("ml", conector.Limite{Chamadas: 10, Janela: time.Second})
	l.Configurar("shopee", conector.Limite{Chamadas: 10, Janela: time.Second})
	l.Recuar("ml", 5*time.Second)
	if w := l.Reservar("ml"); w < 4*time.Second || w > 5*time.Second {
		t.Fatalf("o canal deveria esperar o Retry-After: %v", w)
	}
	if l.Reservar("shopee") != 0 {
		t.Fatal("o recuo de um canal não pode travar o outro")
	}
	*agora = agora.Add(5 * time.Second)
	if l.Reservar("ml") != 0 {
		t.Fatal("passado o Retry-After o canal volta")
	}
	// o recuo só estende, nunca encurta
	l.Recuar("ml", 10*time.Second)
	l.Recuar("ml", time.Second)
	if w := l.Reservar("ml"); w < 9*time.Second {
		t.Fatalf("um recuo menor não pode encurtar o maior: %v", w)
	}
}

func TestLimitadorEsperarRespeitaContexto(t *testing.T) {
	l := NovoLimitador()
	l.Configurar("ml", conector.Limite{Chamadas: 1, Janela: time.Hour})
	if err := l.Esperar(context.Background(), "ml"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := l.Esperar(ctx, "ml"); err == nil {
		t.Fatal("sem ficha por uma hora, Esperar deveria terminar com o contexto")
	}
}

func TestEsperaCrescenteDobraEPara(t *testing.T) {
	var ant time.Duration
	for n := 1; n <= 4; n++ {
		d := EsperaCrescente(n)
		base := 30 * time.Second << (n - 1)
		if d < base || d > base+base/4+time.Second {
			t.Fatalf("tentativa %d: %v fora de [%v, +20%%]", n, d, base)
		}
		if d <= ant/2 {
			t.Fatalf("a espera deveria crescer: %v depois de %v", d, ant)
		}
		ant = d
	}
	if d := EsperaCrescente(50); d > 6*time.Hour+6*time.Hour/4 {
		t.Fatalf("a espera tem teto de 6 horas: %v", d)
	}
}
