package app

import (
	"context"
	"testing"

	"nitrous/api/internal/platform/rede/redetest"
)

// SEG-31: a busca das chaves do Cloudflare Access não segue o 302 (o 3xx vira falha, não uma busca em outro endereço).
func TestCFAccessJWKSNaoSegueRedirecionamento(t *testing.T) {
	r := redetest.Novo(t)
	c := novoCFAccess("time.example", "aud")
	c.jwks = r.Origem.URL
	if _, err := c.baixar(context.Background()); err == nil {
		t.Fatal("o 302 deveria virar erro")
	}
	r.Conferir(t)
}
