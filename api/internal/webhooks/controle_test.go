package webhooks

import "testing"

// DUP-70: a URL usa o detector comum (apperr.TemControle) e continua recusando espaço.
func TestSemControleURL(t *testing.T) {
	for _, v := range []string{"https://exemplo.com/hooks/nitrous", "https://exemplo.com/a?b=c&d=é"} {
		if !semControle(v) {
			t.Errorf("semControle(%q)=false, esperava aceitar", v)
		}
	}
	for _, v := range []string{"https://exemplo.com/a b", "https://exemplo.com/a\nb", "https://exemplo.com/a\tb", "https://exemplo.com/\u00a0",
		"https://exemplo.com/a\u0000", "https://exemplo.com/a\u0085", "https://exemplo.com/a\u2028", "https://exemplo.com/a\u200bb", "https://exemplo.com/\u202eb"} {
		if semControle(v) {
			t.Errorf("semControle(%q)=true, esperava recusar", v)
		}
	}
}
