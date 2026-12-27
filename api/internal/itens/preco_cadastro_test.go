package itens

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// TEST-112: o preço de venda que o cadastro grava (precoDe) e a validação de NCM e CEST. O sigilo do custo está em
// sigilo_custo_test.go.

func ptrTxt(s string) *string { return &s }

func precisaoCom(n int32) num.Precisao { return num.Precisao{Valores: &n} }

func igualA(t *testing.T, nome string, got decimal.Decimal, quer string) {
	t.Helper()
	if !got.Equal(d(quer)) {
		t.Errorf("%s = %s, queria %s", nome, got, quer)
	}
}

func TestPrecoDePrecoInformadoGanhaDaMargem(t *testing.T) {
	tab := tabela{lucro: d("50")}
	// o preço manda: a margem informada (aqui 20) e a da tabela (50) nem entram; o lucro é preço ÷ custo − 1, em %
	lucro, valor := precoDe(d("100"), tab, &PrecoInput{Valor: ptrTxt("150"), LucroPct: ptrTxt("20")}, num.Precisao{})
	igualA(t, "valor", valor, "150")
	igualA(t, "lucro", lucro, "50")

	lucro, valor = precoDe(d("80"), tab, &PrecoInput{Valor: ptrTxt("100")}, num.Precisao{})
	igualA(t, "valor", valor, "100")
	igualA(t, "lucro", lucro, "25")

	// preço abaixo do custo: lucro negativo, sem recusar
	lucro, valor = precoDe(d("100"), tab, &PrecoInput{Valor: ptrTxt("90")}, num.Precisao{})
	igualA(t, "valor", valor, "90")
	igualA(t, "lucro", lucro, "-10")
}

func TestPrecoDeLucroTemQuatroCasas(t *testing.T) {
	tab := tabela{}
	// 100 ÷ 3 − 1 = 32,3333…: 3233,3333 % arredondado em 4 casas
	lucro, _ := precoDe(d("3"), tab, &PrecoInput{Valor: ptrTxt("100")}, num.Precisao{})
	if lucro.String() != "3233.3333" {
		t.Errorf("lucro = %s, queria 3233.3333", lucro)
	}
	// 133,33 ÷ 100 − 1 = 33,33 %
	lucro, valor := precoDe(d("100"), tab, &PrecoInput{Valor: ptrTxt("133.3333")}, num.Precisao{})
	igualA(t, "valor (2 casas)", valor, "133.33")
	igualA(t, "lucro", lucro, "33.33")
}

func TestPrecoDeCustoZeroOuNegativoNaoDividePorZero(t *testing.T) {
	tab := tabela{lucro: d("50")}
	for _, custo := range []string{"0", "-5"} {
		lucro, valor := precoDe(d(custo), tab, &PrecoInput{Valor: ptrTxt("150")}, num.Precisao{})
		igualA(t, "valor com custo "+custo, valor, "150")
		igualA(t, "lucro com custo "+custo, lucro, "0")
	}
	// sem preço informado e sem custo, a margem não tem sobre o que incidir: preço 0, a margem fica registrada
	lucro, valor := precoDe(decimal.Zero, tab, nil, num.Precisao{})
	igualA(t, "valor", valor, "0")
	igualA(t, "lucro", lucro, "50")
}

func TestPrecoDeEmBrancoCaiNaMargemInformadaDepoisNaDaTabela(t *testing.T) {
	tab := tabela{lucro: d("50")}
	custo := d("100")
	casos := []struct {
		nome       string
		in         *PrecoInput
		lucro, val string
	}{
		{"sem entrada", nil, "50", "150"},
		{"entrada vazia", &PrecoInput{}, "50", "150"},
		{"preço em branco, margem informada", &PrecoInput{Valor: ptrTxt("   "), LucroPct: ptrTxt("20")}, "20", "120"},
		{"preço vazio, margem informada", &PrecoInput{Valor: ptrTxt(""), LucroPct: ptrTxt("20")}, "20", "120"},
		{"margem em branco cai na da tabela", &PrecoInput{LucroPct: ptrTxt("  ")}, "50", "150"},
		{"margem vazia cai na da tabela", &PrecoInput{Valor: ptrTxt(""), LucroPct: ptrTxt("")}, "50", "150"},
		{"margem zero informada vale (não é «em branco»)", &PrecoInput{LucroPct: ptrTxt("0")}, "0", "100"},
		{"margem negativa", &PrecoInput{LucroPct: ptrTxt("-10")}, "-10", "90"},
		{"margem com vírgula", &PrecoInput{LucroPct: ptrTxt("12,5")}, "12.5", "112.5"},
	}
	for _, c := range casos {
		lucro, valor := precoDe(custo, tab, c.in, num.Precisao{})
		igualA(t, c.nome+": lucro", lucro, c.lucro)
		igualA(t, c.nome+": valor", valor, c.val)
	}
}

func TestPrecoDePrecisaoDosValores(t *testing.T) {
	tab := tabela{}
	custo := d("10")
	margem := &PrecoInput{LucroPct: ptrTxt("12.3456")}
	// 10 × 1,123456 = 11,23456
	_, v2 := precoDe(custo, tab, margem, num.Precisao{})
	if v2.String() != "11.23" {
		t.Errorf("precisão padrão (2 casas): %s, queria 11.23", v2)
	}
	_, v2 = precoDe(custo, tab, margem, precisaoCom(2))
	if v2.String() != "11.23" {
		t.Errorf("2 casas: %s, queria 11.23", v2)
	}
	_, v4 := precoDe(custo, tab, margem, precisaoCom(4))
	if v4.String() != "11.2346" {
		t.Errorf("4 casas: %s, queria 11.2346", v4)
	}
	// o preço informado também segue a precisão da empresa
	_, v := precoDe(custo, tab, &PrecoInput{Valor: ptrTxt("10.1234")}, precisaoCom(4))
	if v.String() != "10.1234" {
		t.Errorf("preço com 4 casas: %s, queria 10.1234", v)
	}
	lucro, v := precoDe(custo, tab, &PrecoInput{Valor: ptrTxt("10.1234")}, precisaoCom(2))
	if v.String() != "10.12" {
		t.Errorf("preço com 4 casas e empresa em 2: %s, queria 10.12", v)
	}
	igualA(t, "lucro sobre o preço já arredondado", lucro, "1.2")
	// o lucro usa o preço arredondado nas casas da empresa
	lucro, _ = precoDe(custo, tab, &PrecoInput{Valor: ptrTxt("10.1234")}, precisaoCom(4))
	igualA(t, "lucro com 4 casas", lucro, "1.234")
}

func TestPrecoDeMargemSobreCustoComDespesas(t *testing.T) {
	// o custo que chega é o final (custo + despesas): 80 + 15 + 5 = 100
	custoFinal := d("80").Add(d("15")).Add(d("5"))
	lucro, valor := precoDe(custoFinal, tabela{lucro: d("30")}, nil, num.Precisao{})
	igualA(t, "valor", valor, "130")
	igualA(t, "lucro", lucro, "30")
}

func TestValidarNCMCEST(t *testing.T) {
	casos := []struct {
		nome, ncm, cest string
		querNCM         string
		querCEST        string
		erros           []string
	}{
		{"vazios valem", "", "", "", "", nil},
		{"só espaço vale", "  ", " ", "", "", nil},
		{"8 e 7 dígitos", "22030000", "0300100", "22030000", "0300100", nil},
		{"com pontos e traço", "2203.00.00", "03.001.00", "22030000", "0300100", nil},
		{"NCM curto", "2203000", "", "2203000", "", []string{"ncm"}},
		{"NCM longo", "220300000", "", "220300000", "", []string{"ncm"}},
		{"CEST curto", "", "030010", "", "030010", []string{"cest"}},
		{"CEST longo", "", "03001000", "", "03001000", []string{"cest"}},
		{"os dois errados", "123", "45", "123", "45", []string{"cest", "ncm"}},
		{"letras caem e sobra menos de 8", "ABC2203", "", "2203", "", []string{"ncm"}},
		{"só letras vira vazio e vale", "ABCDEFGH", "ABCDEFG", "", "", nil},
		{"NCM bom e CEST ruim", "22030000", "1", "22030000", "1", []string{"cest"}},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		ncm, cest := validarNCMCEST(f, c.ncm, c.cest)
		if ncm != c.querNCM || cest != c.querCEST {
			t.Errorf("%s: (%q, %q), queria (%q, %q)", c.nome, ncm, cest, c.querNCM, c.querCEST)
		}
		var campos []string
		for k := range f {
			campos = append(campos, k)
		}
		if len(campos) != len(c.erros) {
			t.Errorf("%s: campos com erro %v, queria %v", c.nome, campos, c.erros)
			continue
		}
		for _, e := range c.erros {
			if _, ok := f[e]; !ok {
				t.Errorf("%s: faltou o erro de %s (veio %v)", c.nome, e, f)
			}
		}
	}
	f := apperr.Fields{}
	validarNCMCEST(f, "1", "1")
	if f["ncm"] != "O NCM tem 8 números." || f["cest"] != "O CEST tem 7 números." {
		t.Errorf("mensagens: %v", f)
	}
	if strings.TrimSpace(f["ncm"]) == "" {
		t.Error("mensagem do NCM vazia")
	}
}
