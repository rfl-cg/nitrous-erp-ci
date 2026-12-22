package texto

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

func TestCabe(t *testing.T) {
	casos := []struct {
		nome  string
		valor string
		cabe  bool
	}{
		{"vazio", "", true},
		{"no limite", strings.Repeat("a", 5), true},
		{"passa", strings.Repeat("a", 6), false},
		{"conta runas, não bytes", strings.Repeat("é", 5), true},
		{"runas acima do limite", strings.Repeat("é", 6), false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := apperr.Fields{}
			if got := Cabe(f, "nome", c.valor, 5, "O nome"); got != c.cabe {
				t.Fatalf("Cabe = %v, quer %v", got, c.cabe)
			}
			if c.cabe && len(f) != 0 {
				t.Fatalf("não devia registrar erro: %v", f)
			}
			if !c.cabe && f["nome"] != "O nome passa de 5 caracteres." {
				t.Fatalf("mensagem = %q", f["nome"])
			}
		})
	}
}

func TestCabeComCampoNulo(t *testing.T) {
	var f apperr.Fields
	if !Cabe(f, "nome", "ok", 5, "O nome") {
		t.Fatal("texto curto devia caber com Fields nulo")
	}
}

func TestCabeEndereco(t *testing.T) {
	f := apperr.Fields{}
	if !CabeEndereco(f, "destinatario.", strings.Repeat("é", MaxEndereco), strings.Repeat("9", MaxNumeroEndereco), strings.Repeat("c", MaxComplemento),
		strings.Repeat("b", MaxEndereco), strings.Repeat("ç", MaxEndereco)) || len(f) != 0 {
		t.Fatalf("o endereço no teto devia caber: %v", f)
	}
	f = apperr.Fields{}
	if CabeEndereco(f, "enderecos[1].", strings.Repeat("l", MaxEndereco+1), "S/N", strings.Repeat("c", MaxComplemento+1), "Centro",
		strings.Repeat("x", MaxEndereco+1)) {
		t.Fatal("o endereço acima do teto não devia caber")
	}
	for _, campo := range []string{"enderecos[1].logradouro", "enderecos[1].complemento", "enderecos[1].cidade"} {
		if f[campo] == "" {
			t.Errorf("faltou o erro de %s: %v", campo, f)
		}
	}
	if len(f) != 3 {
		t.Errorf("só logradouro, complemento e cidade passam do teto: %v", f)
	}
}

func TestCabeLista(t *testing.T) {
	casos := []struct {
		nome string
		n    int
		cabe bool
	}{
		{"vazia", 0, true},
		{"no limite", 5, true},
		{"passa", 6, false},
		{"muito acima", 200000, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := apperr.Fields{}
			if got := CabeLista(f, "contatos", c.n, 5, "A lista de contatos"); got != c.cabe {
				t.Fatalf("CabeLista(%d, 5) = %v, quer %v", c.n, got, c.cabe)
			}
			msg, tem := f["contatos"]
			if tem == c.cabe {
				t.Fatalf("erro no campo = %v, quer %v", tem, !c.cabe)
			}
			if !c.cabe && msg != "A lista de contatos passa de 5 itens." {
				t.Errorf("mensagem = %q", msg)
			}
		})
	}
}

// As constantes das listas só sobem e ficam acima do maior uso real: o que cabe hoje continua cabendo (SEG-37, regra 11).
func TestTetosDasListasNaoDesceram(t *testing.T) {
	pisos := map[string]struct{ valor, piso int }{
		"MaxIDsLote":          {MaxIDsLote, 1000}, // a ação em massa de produtos e cadastros aceita 1000
		"MaxLojas":            {MaxLojas, 200},
		"MaxLinhasFilho":      {MaxLinhasFilho, 200},
		"MaxParcelas":         {MaxParcelas, 120}, // o parcelamento do Financeiro e o cobr da NF-e
		"MaxPagamentosNota":   {MaxPagamentosNota, 100},
		"MaxNFeReferenciadas": {MaxNFeReferenciadas, 500},
		"MaxItensCotacao":     {MaxItensCotacao, 500}, // o mesmo de CotacaoInput.itens
	}
	for nome, c := range pisos {
		if c.valor < c.piso {
			t.Errorf("%s = %d, o piso é %d: o teto só sobe", nome, c.valor, c.piso)
		}
	}
}
