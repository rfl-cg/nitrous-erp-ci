package assistente

import (
	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/acesso"
	"testing"
)

func TestAcessoPERM38(t *testing.T) {
	v := decimal.NewFromInt
	a, b, c := v(1000), v(500), v(1200)
	ia, doc := acesso.LimiteEfetivo{Teto: &a}, acesso.LimiteEfetivo{Livre: &b, Teto: &c}
	if aviso, err := faixaIA(a, ia, doc); !aviso || err != nil {
		t.Fatal(aviso, err)
	}
	if _, err := faixaIA(v(1001), ia, doc); err == nil {
		t.Fatal("ultrapassou o teto")
	}
	if _, err := faixaIA(v(1201), acesso.LimiteEfetivo{}, doc); err == nil {
		t.Fatal("ampliou o acesso da pessoa")
	}
}
