package numeracao

import (
	"nitrous/api/internal/platform/num"

	"context"
	"errors"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// fake grava a ordem das chamadas e responde com o que o teste definiu.
type fake struct {
	chamadas []string
	ocupados map[int64]bool
	ultimo   int64
	errs     map[string]error
	elevado  []int64
}

func (f *fake) ops() OperacoesNumero {
	return OperacoesNumero{
		Travar: func() error { f.chamadas = append(f.chamadas, "travar"); return f.errs["travar"] },
		Livre: func(n int64) (bool, error) {
			f.chamadas = append(f.chamadas, "livre")
			return !f.ocupados[n], f.errs["livre"]
		},
		Elevar: func(n int64) error {
			f.chamadas = append(f.chamadas, "elevar")
			f.elevado = append(f.elevado, n)
			return f.errs["elevar"]
		},
		Avancar: func() (int64, error) {
			f.chamadas = append(f.chamadas, "avancar")
			f.ultimo++
			return f.ultimo, f.errs["avancar"]
		},
	}
}

func conta(chamadas []string, nome string) int {
	c := 0
	for _, x := range chamadas {
		if x == nome {
			c++
		}
	}
	return c
}

func TestEscolher_InformadoLivre(t *testing.T) {
	f := &fake{}
	n, err := Escolher(context.Background(), num.Ptr[int64](50), 1, f.ops())
	if err != nil || n != 50 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if got := f.chamadas; len(got) != 3 || got[0] != "travar" || got[1] != "livre" || got[2] != "elevar" {
		t.Fatalf("ordem: %v", got)
	}
	if len(f.elevado) != 1 || f.elevado[0] != 50 {
		t.Fatalf("elevou %v", f.elevado)
	}
}

func TestEscolher_InformadoRepetido(t *testing.T) {
	f := &fake{ocupados: map[int64]bool{7: true}}
	_, err := Escolher(context.Background(), num.Ptr[int64](7), 3, f.ops())
	var pe *apperr.Error
	if !errors.As(err, &pe) {
		t.Fatalf("esperava apperr, veio %v", err)
	}
	if pe.Fields["numero"] != "Já existe a nota nº 7 na série 3 desta loja." {
		t.Fatalf("mensagem: %v", pe.Fields)
	}
	if conta(f.chamadas, "elevar") != 0 || conta(f.chamadas, "avancar") != 0 {
		t.Fatalf("não podia elevar nem avançar: %v", f.chamadas)
	}
}

// Informado zero ou negativo vale como «sem número».
func TestEscolher_InformadoNaoPositivoAvanca(t *testing.T) {
	for _, v := range []*int64{nil, num.Ptr[int64](0), num.Ptr[int64](-4)} {
		f := &fake{ultimo: 9}
		n, err := Escolher(context.Background(), v, 1, f.ops())
		if err != nil || n != 10 || conta(f.chamadas, "elevar") != 0 {
			t.Fatalf("n=%d err=%v chamadas=%v", n, err, f.chamadas)
		}
	}
}

func TestEscolher_PrimeiroLivre(t *testing.T) {
	f := &fake{}
	n, err := Escolher(context.Background(), nil, 1, f.ops())
	if err != nil || n != 1 || conta(f.chamadas, "avancar") != 1 || f.chamadas[0] != "travar" {
		t.Fatalf("n=%d err=%v chamadas=%v", n, err, f.chamadas)
	}
}

func TestEscolher_SoOTerceiroLivre(t *testing.T) {
	f := &fake{ocupados: map[int64]bool{1: true, 2: true}}
	n, err := Escolher(context.Background(), nil, 1, f.ops())
	if err != nil || n != 3 || conta(f.chamadas, "avancar") != 3 || conta(f.chamadas, "livre") != 3 {
		t.Fatalf("n=%d err=%v chamadas=%v", n, err, f.chamadas)
	}
}

func TestEscolher_MilOcupados(t *testing.T) {
	ocupados := map[int64]bool{}
	for i := int64(1); i <= 1001; i++ {
		ocupados[i] = true
	}
	f := &fake{ocupados: ocupados}
	_, err := Escolher(context.Background(), nil, 1, f.ops())
	var pe *apperr.Error
	if !errors.As(err, &pe) || pe.Msg != "Não foi possível encontrar um número livre para a nota." {
		t.Fatalf("erro: %v", err)
	}
	if conta(f.chamadas, "avancar") != 1000 {
		t.Fatalf("avançou %d vezes, esperava 1000", conta(f.chamadas, "avancar"))
	}
}

func TestEscolher_ErroDeCadaOperacaoSobe(t *testing.T) {
	boom := errors.New("boom")
	casos := []struct {
		op        string
		informado *int64
	}{
		{"travar", nil}, {"travar", num.Ptr[int64](5)}, {"livre", num.Ptr[int64](5)}, {"elevar", num.Ptr[int64](5)}, {"avancar", nil}, {"livre", nil},
	}
	for _, c := range casos {
		f := &fake{errs: map[string]error{c.op: boom}}
		_, err := Escolher(context.Background(), c.informado, 1, f.ops())
		if !errors.Is(err, boom) {
			t.Fatalf("%s (informado=%v): erro %v", c.op, c.informado, err)
		}
		if c.op == "travar" && len(f.chamadas) != 1 {
			t.Fatalf("depois de travar com erro não pode seguir: %v", f.chamadas)
		}
	}
}
