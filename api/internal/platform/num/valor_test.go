package num

import (
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

func TestValorPositivo(t *testing.T) {
	casos := []struct {
		nome, v string
		erro    bool
	}{
		{"zero", "0", true},
		{"negativo", "-0.01", true},
		{"positivo", "0.01", false},
		{"inteiro", "10", false},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		v := decimal.RequireFromString(c.v)
		if got := ValorPositivo(f, "valor", v); !got.Equal(v) {
			t.Errorf("%s: devolveu %s, queria %s", c.nome, got, v)
		}
		if c.erro {
			if f["valor"] != "Informe um valor maior que zero." || len(f) != 1 {
				t.Errorf("%s: campos = %v, queria a mensagem em valor", c.nome, f)
			}
		} else if len(f) != 0 {
			t.Errorf("%s: campos = %v, queria nenhum erro", c.nome, f)
		}
	}
}

func TestMoedaPositiva(t *testing.T) {
	casos := []struct {
		nome, s string
		quer    string // mensagem esperada em «valor» ("" = sem erro)
	}{
		{"zero", "0", MsgValorPositivo},
		{"vazio", "", MsgValorPositivo},
		{"negativo", "-5", MsgValorPositivo},
		{"positivo", "12,50", ""},
		{"ponto decimal", "12.5", ""},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		MoedaPositiva(f, "valor", c.s)
		if c.quer == "" {
			if len(f) != 0 {
				t.Errorf("%s: campos = %v, queria nenhum erro", c.nome, f)
			}
		} else if f["valor"] != c.quer || len(f) != 1 {
			t.Errorf("%s: campos = %v, queria %q em valor", c.nome, f, c.quer)
		}
	}
}

// Texto inválido e casas demais ficam com a mensagem de formato (Fields.Add não sobrescreve): a de «maior que zero» não a cobre.
func TestMoedaPositivaMantemOErroDeFormato(t *testing.T) {
	for _, s := range []string{"abc", "1,234"} {
		f := apperr.Fields{}
		MoedaPositiva(f, "valor", s)
		if len(f) != 1 || f["valor"] == "" || f["valor"] == MsgValorPositivo {
			t.Errorf("%q: campos = %v, queria só a mensagem de formato", s, f)
		}
	}
	// Campo que já tinha erro antes também fica com o primeiro.
	f := apperr.Fields{"valor": "Já tinha."}
	MoedaPositiva(f, "valor", "0")
	if f["valor"] != "Já tinha." {
		t.Errorf("campos = %v, queria o erro anterior", f)
	}
}

func TestMensagensDeValorEPreco(t *testing.T) {
	if MsgValorPositivo != "Informe um valor maior que zero." || MsgPrecoPositivo != "Informe um preço maior que zero." {
		t.Errorf("as frases mudaram (a API e os testes de tela as repetem): %q, %q", MsgValorPositivo, MsgPrecoPositivo)
	}
}
