package texto

import "testing"

func TestNulo(t *testing.T) {
	if Nulo("") != nil {
		t.Error(`Nulo("") deveria ser nil`)
	}
	for _, s := range []string{" ", "texto"} {
		if p := Nulo(s); p == nil || *p != s {
			t.Errorf("Nulo(%q) = %v, quer ponteiro para %q (sem aparar)", s, p, s)
		}
	}
}
