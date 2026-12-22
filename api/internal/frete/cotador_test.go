package frete

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCotarComCache(t *testing.T) {
	cache := NovoCache(time.Minute, 10)
	chamadas := 0
	ops := []Opcao{{ServicoID: "1", Servico: "Teste"}}
	dados := func(e *ErroAPI) bool { return strings.Contains(strings.ToLower(e.Msg), "cep") }
	cotar := func(r []Opcao, err error) func() ([]Opcao, error) {
		return func() ([]Opcao, error) { chamadas++; return r, err }
	}

	// sucesso: guarda; a segunda chamada vem do cache
	for i := 0; i < 2; i++ {
		got, err := CotarComCache(cache, "k", cotar(ops, nil), dados)
		if err != nil || len(got) != 1 {
			t.Fatalf("sucesso: %v %v", got, err)
		}
	}
	if chamadas != 1 {
		t.Fatalf("o cache não acertou: %d chamadas", chamadas)
	}

	// credencial inválida
	_, err := CotarComCache(cache, "c", cotar(nil, &ErroAPI{Status: 401, Msg: "token"}), dados)
	if !errors.Is(err, ErrCredencial) {
		t.Fatalf("credencial: %v", err)
	}
	// CEP inválido (regra do provedor) e a mesma mensagem sem a regra
	_, err = CotarComCache(cache, "d", cotar(nil, &ErroAPI{Status: 400, Msg: "CEP inválido"}), dados)
	if !errors.Is(err, ErrDados) {
		t.Fatalf("dados: %v", err)
	}
	_, err = CotarComCache(nil, "d", cotar(nil, &ErroAPI{Status: 400, Msg: "CEP inválido"}), nil)
	if errors.Is(err, ErrDados) || err == nil {
		t.Fatalf("sem regra de dados o erro passa como veio: %v", err)
	}
	// erro de rede passa como veio e não vai para o cache
	rede := errors.New("timeout")
	for i := 0; i < 2; i++ {
		if _, err := CotarComCache(cache, "r", cotar(nil, rede), dados); !errors.Is(err, rede) {
			t.Fatalf("rede: %v", err)
		}
	}
	if _, ok := cache.Pegar("r"); ok {
		t.Fatal("erro não pode ir para o cache")
	}
	// cache nil funciona
	if got, err := CotarComCache(nil, "k", cotar(ops, nil), nil); err != nil || len(got) != 1 {
		t.Fatalf("sem cache: %v %v", got, err)
	}
}
