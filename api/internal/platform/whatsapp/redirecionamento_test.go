package whatsapp

import (
	"context"
	"testing"

	"nitrous/api/internal/platform/rede/redetest"
)

// SEG-31: o cliente padrão da Evolution não segue o 302; o cabeçalho apikey (próprio, que o net/http não tira na troca de domínio) não vai junto.
func TestEvolutionNaoSegueRedirecionamento(t *testing.T) {
	r := redetest.Novo(t)
	e := &Evolution{URL: r.Origem.URL, Chave: "segredo-evolution", Instancia: "i"} // HTTP nil = cliente padrão
	if _, err := e.Estado(context.Background()); err == nil {
		t.Fatal("o 302 deveria virar erro")
	}
	r.Conferir(t, "apikey")
}
