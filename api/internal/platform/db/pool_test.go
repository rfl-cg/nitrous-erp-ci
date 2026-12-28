package db

import (
	"context"
	"testing"
)

// ROB-02: pool_max_conns da URL vence o padrão do pool Sys; sem a opção, vale MaxConnsSys. (O pool não conecta ao criar.)
func TestAbrirRespeitaPoolMaxConns(t *testing.T) {
	const base = "postgres://x:y@127.0.0.1:1/nada?sslmode=disable"
	casos := []struct {
		nome, url string
		maxConns  int32
		esperado  int32
	}{
		{"URL vence o padrão", base + "&pool_max_conns=7", MaxConnsSys, 7},
		{"sem a opção vale o padrão", base, MaxConnsSys, MaxConnsSys},
		{"texto na senha não conta", "postgres://x:pool_max_conns=3@127.0.0.1:1/nada?sslmode=disable", MaxConnsSys, MaxConnsSys},
		{"formato chave=valor", "host=127.0.0.1 port=1 user=x password=y dbname=nada sslmode=disable pool_max_conns=4", MaxConnsSys, 4},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			p, err := abrir(context.Background(), c.url, c.maxConns, LimitesPadrao())
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			if got := p.Config().MaxConns; got != c.esperado {
				t.Fatalf("MaxConns = %d, esperava %d", got, c.esperado)
			}
		})
	}
}
