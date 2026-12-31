package aprovacaomcp

import "testing"

func TestClasse(t *testing.T) {
	for _, c := range Classes {
		got, ok := classe(c.Chave)
		if !ok || got.Chave != c.Chave {
			t.Errorf("classe(%q) não achou a própria classe", c.Chave)
		}
	}
	for _, k := range []string{"", "inventada", "FISCAL", "fiscal "} {
		if _, ok := classe(k); ok {
			t.Errorf("classe(%q) não deveria existir", k)
		}
	}
}

func TestClassesCatalogo(t *testing.T) {
	vistas := map[string]bool{}
	for _, c := range Classes {
		if vistas[c.Chave] {
			t.Errorf("chave %q repetida", c.Chave)
		}
		vistas[c.Chave] = true
		if !modoValido(c.Padrao) {
			t.Errorf("classe %q com padrão inválido %q", c.Chave, c.Padrao)
		}
	}
	if c, _ := classe(ClasseLeitura); !c.Fixa || c.Padrao != ModoLiberar {
		t.Error("leitura deve ser fixa e liberada")
	}
	if c, _ := classe("fiscal"); c.Padrao != ModoBloquear {
		t.Error("emissão fiscal deve nascer bloqueada")
	}
}

func TestModoValido(t *testing.T) {
	casos := map[string]bool{ModoLiberar: true, ModoPedir: true, ModoBloquear: true, "": false, "Liberar": false, "aprovar": false, "pedir ": false}
	for m, want := range casos {
		if got := modoValido(m); got != want {
			t.Errorf("modoValido(%q)=%v", m, got)
		}
	}
}
