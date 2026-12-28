package db

import "testing"

func TestEscaparLike(t *testing.T) {
	for in, want := range map[string]string{`C:\Mat`: `C:\\Mat`, `100%`: `100\%`, `a_b`: `a\_b`, `\%_`: `\\\%\_`, `simples`: `simples`, ``: ``} {
		if got := EscaparLike(in); got != want {
			t.Errorf("EscaparLike(%q) = %q, queria %q", in, got, want)
		}
	}
}
