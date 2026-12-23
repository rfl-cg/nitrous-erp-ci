package num

import (
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

func TestQuantidadePositiva(t *testing.T) {
	casos := []struct {
		nome string
		q    string
		erro bool
	}{
		{"zero", "0", true},
		{"negativo", "-1", true},
		{"positivo", "0.001", false},
		{"inteiro", "5", false},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		q := decimal.RequireFromString(c.q)
		if got := QuantidadePositiva(f, "quantidade", q); !got.Equal(q) {
			t.Errorf("%s: devolveu %s, queria %s", c.nome, got, q)
		}
		if c.erro {
			if f["quantidade"] != "Informe uma quantidade maior que zero." || len(f) != 1 {
				t.Errorf("%s: campos = %v, queria a mensagem em quantidade", c.nome, f)
			}
		} else if len(f) != 0 {
			t.Errorf("%s: campos = %v, queria nenhum erro", c.nome, f)
		}
	}
}

// O campo que já tem erro de formato fica com a mensagem de formato (apperr.Fields.Add não sobrescreve).
func TestQuantidadePositivaMantemOErroDeFormato(t *testing.T) {
	f := apperr.Fields{}
	var p Precisao
	if q := p.QuantidadePositiva(f, "quantidade", "abc"); !q.IsZero() {
		t.Fatalf("quantidade = %s, queria zero", q)
	}
	if len(f) != 1 || f["quantidade"] == "" || f["quantidade"] == MsgQuantidadePositiva {
		t.Errorf("campos = %v, queria só a mensagem de formato", f)
	}
}

func TestPrecisaoQuantidadePositiva(t *testing.T) {
	duas := int32(2)
	casos := []struct {
		nome string
		p    Precisao
		s    string
		quer string // mensagem esperada em «quantidade» ("" = sem erro)
	}{
		{"zero", Precisao{}, "0", MsgQuantidadePositiva},
		{"negativo", Precisao{}, "-2", MsgQuantidadePositiva},
		{"positivo", Precisao{}, "2", ""},
		{"casas demais, positivo", Precisao{Quantidades: &duas}, "1.234", "Informe um número com no máximo 2 casas decimais."},
		{"zero com casas configuradas", Precisao{Quantidades: &duas}, "0", MsgQuantidadePositiva},
		{"positivo nas casas", Precisao{Quantidades: &duas}, "1.25", ""},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		c.p.QuantidadePositiva(f, "quantidade", c.s)
		if f["quantidade"] != c.quer {
			t.Errorf("%s: mensagem = %q, queria %q", c.nome, f["quantidade"], c.quer)
		}
	}
}

func TestQuantidadePositivaOk(t *testing.T) {
	casos := []struct {
		nome, q string
		ok      bool
	}{
		{"zero", "0", false},
		{"negativo", "-1", false},
		{"positivo", "0.001", true},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		q := decimal.RequireFromString(c.q)
		got, ok := QuantidadePositivaOk(f, "quantidade", q)
		if !got.Equal(q) || ok != c.ok {
			t.Errorf("%s: (%s, %v), queria (%s, %v)", c.nome, got, ok, q, c.ok)
		}
		if c.ok != (len(f) == 0) || (!c.ok && f["quantidade"] != MsgQuantidadePositiva) {
			t.Errorf("%s: campos = %v", c.nome, f)
		}
	}
}

func TestLerQuantidadePositiva(t *testing.T) {
	casos := []struct {
		nome, s string
		quer    string
		ok      bool
		msg     string // mensagem esperada em «quantidade» ("" = sem erro; "formato" = qualquer uma que não seja a de positivo)
	}{
		{"zero", "0", "0", false, MsgQuantidadePositiva},
		{"vazio", "", "0", false, MsgQuantidadePositiva},
		{"negativo", "-3", "-3", false, MsgQuantidadePositiva},
		{"positivo", "2.5", "2.5", true, ""},
		{"vírgula", "2,5", "2.5", true, ""},
		{"texto inválido", "abc", "0", false, "formato"},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		got, ok := LerQuantidadePositiva(f, "quantidade", c.s)
		if !got.Equal(decimal.RequireFromString(c.quer)) || ok != c.ok {
			t.Errorf("%s: (%s, %v), queria (%s, %v)", c.nome, got, ok, c.quer, c.ok)
		}
		switch c.msg {
		case "":
			if len(f) != 0 {
				t.Errorf("%s: campos = %v, queria nenhum erro", c.nome, f)
			}
		case "formato":
			if len(f) != 1 || f["quantidade"] == "" || f["quantidade"] == MsgQuantidadePositiva {
				t.Errorf("%s: campos = %v, queria só a mensagem de formato (não duplica)", c.nome, f)
			}
		default:
			if len(f) != 1 || f["quantidade"] != c.msg {
				t.Errorf("%s: campos = %v, queria %q", c.nome, f, c.msg)
			}
		}
	}
	// Campo que já tem erro fica com o primeiro.
	f := apperr.Fields{"quantidade": "Já tinha."}
	if _, ok := LerQuantidadePositiva(f, "quantidade", "0"); ok || f["quantidade"] != "Já tinha." {
		t.Errorf("campos = %v, ok = %v, queria o erro anterior e ok=false", f, ok)
	}
}

func TestDecQuantidadePositiva(t *testing.T) {
	casos := []struct {
		nome, s string
		quer    string
		ok      bool
		msg     string // mensagem esperada em «quantidade» ("" = sem erro; "formato" = qualquer uma que não seja a de positivo)
	}{
		{"vazio", "", "0", false, MsgQuantidadePositiva},
		{"zero", "0", "0", false, MsgQuantidadePositiva},
		{"negativo", "-1", "-1", false, MsgQuantidadePositiva},
		{"texto inválido", "abc", "0", false, "formato"},
		{"vírgula", "1,5", "1.5", true, ""},
		{"milhar e vírgula", "1.234,5678", "1234.5678", true, ""},
		{"5 casas (o Dec aceita até 4)", "1.23456", "0", false, "formato"},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		got, ok := DecQuantidadePositiva(f, "quantidade", c.s)
		if !got.Equal(decimal.RequireFromString(c.quer)) || ok != c.ok {
			t.Errorf("%s: (%s, %v), queria (%s, %v)", c.nome, got, ok, c.quer, c.ok)
		}
		switch c.msg {
		case "":
			if len(f) != 0 {
				t.Errorf("%s: campos = %v, queria nenhum erro", c.nome, f)
			}
		case "formato":
			if len(f) != 1 || f["quantidade"] == "" || f["quantidade"] == MsgQuantidadePositiva {
				t.Errorf("%s: campos = %v, queria só a mensagem de formato (não duplica)", c.nome, f)
			}
		default:
			if len(f) != 1 || f["quantidade"] != c.msg {
				t.Errorf("%s: campos = %v, queria %q", c.nome, f, c.msg)
			}
		}
	}
}

// ROB-125: quantidade × fator que arredonda para zero é recusada no campo da linha; o que fica positivo passa e volta igual à conta
// antiga (Mul + Round).
func TestQuantidadeBase(t *testing.T) {
	casos := []struct {
		nome       string
		qtd, fator string
		casas      int32
		quer       string
		recusa     bool
	}{
		{"0,001 × 0,0001 a 4 casas", "0.001", "0.0001", 4, "0", true},
		{"0,001 × 0,0001 a 10 casas (compra)", "0.001", "0.0001", CasasQuantidadeArmazenada, "0.0000001", false},
		{"meio centésimo some", "0.4", "0.0001", 4, "0", true},
		{"0,5 × 0,0001 chega a 0,0001", "0.5", "0.0001", 4, "0.0001", false},
		{"caixa de 12", "2", "12", 4, "24", false},
		{"fator fracionado", "3", "0.3333", 4, "0.9999", false},
		{"arredonda para cima sem zerar", "0.001", "0.1", 4, "0.0001", false},
		{"quantidade zero não é julgada aqui", "0", "12", 4, "0", false},
		{"fator zero não é julgado aqui", "2", "0", 4, "0", false},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		got := QuantidadeBase(f, "itens.0.quantidade", decimal.RequireFromString(c.qtd), decimal.RequireFromString(c.fator), c.casas)
		if !got.Equal(decimal.RequireFromString(c.quer)) {
			t.Errorf("%s: devolveu %s, queria %s", c.nome, got, c.quer)
		}
		if c.recusa {
			if f["itens.0.quantidade"] != MsgQuantidadeBaseZero || len(f) != 1 {
				t.Errorf("%s: campos = %v, queria a recusa em itens.0.quantidade", c.nome, f)
			}
		} else if len(f) != 0 {
			t.Errorf("%s: campos = %v, queria nenhum erro", c.nome, f)
		}
	}
}

func TestQuantidadeBaseMantemOErroDoCampo(t *testing.T) {
	f := apperr.Fields{"q": "formato"}
	QuantidadeBase(f, "q", decimal.RequireFromString("0.001"), decimal.RequireFromString("0.0001"), 4)
	if f["q"] != "formato" {
		t.Errorf("campos = %v, queria o primeiro erro mantido", f)
	}
}
