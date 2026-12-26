package iam

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// SEG-26: o hash falso é um só, calculado uma vez, e 20 goroutines o pedem ao mesmo tempo sem corrida (rode com -race).
// Todas recebem o mesmo texto, e ele é um hash Argon2id de verdade: a conferência gasta o mesmo trabalho que a de uma conta
// real e nenhuma senha chuta o hash falso.
func TestHashFalsoUmSoSemCorrida(t *testing.T) {
	const n = 20
	hashes := make([]string, n)
	var ini, fim sync.WaitGroup
	ini.Add(1)
	for i := range n {
		fim.Add(1)
		go func() {
			defer fim.Done()
			ini.Wait()
			hashes[i] = HashFalso()
		}()
	}
	ini.Done()
	fim.Wait()
	for i, h := range hashes {
		if h == "" || h != hashes[0] {
			t.Fatalf("goroutine %d: hash %q difere do da 0 (%q)", i, h, hashes[0])
		}
	}
	for _, senha := range []string{"", "senha-errada-123", "senha-forte-123"} {
		if ok, err := ConfereSenha(context.Background(), hashes[0], senha); err != nil || ok {
			t.Fatalf("senha %q contra o hash falso: ok=%v err=%v", senha, ok, err)
		}
	}
}

// SEG-27: depois de AquecerHashFalso, nenhum login recalcula o hash falso. Troca o cálculo por um contador (sem banco e sem tempo
// absoluto): o aquecimento calcula uma vez, e as chamadas seguintes devolvem o mesmo valor sem chamar o cálculo de novo.
func TestAquecerHashFalsoCalculaUmaVez(t *testing.T) {
	original := hashFalso
	t.Cleanup(func() { hashFalso = original })
	var chamadas atomic.Int32
	hashFalso = novoHashFalso(func() string {
		chamadas.Add(1)
		h, err := HashSenha(context.Background(), "senha-que-ninguem-tem")
		if err != nil {
			t.Error(err)
		}
		return h
	})
	select {
	case <-AquecerHashFalso(context.Background()):
	case <-time.After(30 * time.Second):
		t.Fatal("o aquecimento do hash falso não terminou")
	}
	if n := chamadas.Load(); n != 1 {
		t.Fatalf("o aquecimento calculou o hash %d vezes; queria 1", n)
	}
	h := HashFalso()
	for range 5 {
		if again := HashFalso(); again != h || h == "" {
			t.Fatalf("o hash falso mudou depois do aquecimento: %q x %q", h, again)
		}
	}
	<-AquecerHashFalso(context.Background()) // aquecer de novo também não recalcula
	if n := chamadas.Load(); n != 1 {
		t.Fatalf("depois do aquecimento o hash foi recalculado: %d chamadas", n)
	}
}
