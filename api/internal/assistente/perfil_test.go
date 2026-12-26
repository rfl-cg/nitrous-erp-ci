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

func TestAcessoPERM38DevidoDoLancamento(t *testing.T) {
	d := func(c map[string]any) string {
		v, ok := devidoLancamento(c)
		if !ok {
			return "inválido"
		}
		return v.StringFixed(2)
	}
	if got := d(map[string]any{"valor": "50,00"}); got != "50.00" {
		t.Fatal("só o valor:", got)
	}
	if got := d(map[string]any{"valor": "50,00", "juros": "950,00"}); got != "1000.00" {
		t.Fatal("juros contam para o teto:", got)
	}
	if got := d(map[string]any{"valor": "1000", "juros": "10", "desconto": "500"}); got != "510.00" {
		t.Fatal("desconto abate:", got)
	}
	if got := d(map[string]any{"valor": float64(80), "juros": "", "desconto": nil}); got != "80.00" {
		t.Fatal("vazio é zero:", got)
	}
	if got := d(map[string]any{"valor": "50", "juros": "abc"}); got != "inválido" {
		t.Fatal("juros que não é número não passa:", got)
	}
	if got := d(map[string]any{"juros": "5"}); got != "inválido" {
		t.Fatal("sem valor não passa:", got)
	}
}

// Toda proposta declara se carrega dinheiro: com dinheiro, ou tem conferência própria (criar_lancamento, criar_orcamento ou um extrator
// ligado em app.go) ou não passa com teto configurado; sem dinheiro, declara SemValor.
func TestAcessoPERM38PropostasSemDinheiroDeclaradas(t *testing.T) {
	for _, n := range []string{"criar_compromisso", "criar_lembrete", "criar_tarefa", "criar_cliente", "transferir_estoque"} {
		if !propostaSemValor(n) {
			t.Fatalf("%s não carrega dinheiro e precisa declarar SemValor", n)
		}
	}
	for _, n := range []string{"baixar_lancamento", "lancar_compra", "fazer_ajuste_estoque", "criar_lancamento", "criar_orcamento"} {
		if propostaSemValor(n) {
			t.Fatalf("%s carrega dinheiro e não pode declarar SemValor", n)
		}
	}
}
