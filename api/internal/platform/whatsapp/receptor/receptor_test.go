package receptor

import (
	"testing"

	"nitrous/api/internal/platform/rede"
)

// DUP-72 (revisão): o IP do log do webhook recusado sai mascarado também quando vem com a porta (conexão direta).
func TestIPDoLog(t *testing.T) {
	casos := map[string]string{
		"172.18.0.5:4321":  rede.MascararIP("172.18.0.5"),
		"172.18.0.5":       rede.MascararIP("172.18.0.5"),
		"[2001:db8::1]:80": rede.MascararIP("2001:db8::1"),
		"":                 rede.MascararIP(""),
	}
	for in, quer := range casos {
		if got := IPDoLog(in); got != quer {
			t.Errorf("IPDoLog(%q) = %q, quer %q", in, got, quer)
		}
	}
	if IPDoLog("172.18.0.5:4321") == "" {
		t.Fatal("IP com porta não pode sumir do log")
	}
}

// TestAutorizado: o segredo do webhook confere por token.Igual (DUP-118): um caractere a mais é recusado como qualquer
// outro segredo errado, e o tamanho não vaza.
func TestAutorizado(t *testing.T) {
	r := Rota{Segredo: "segredo-do-webhook"}
	casos := []struct {
		cab  string
		quer bool
	}{
		{"Bearer segredo-do-webhook", true},
		{"bearer segredo-do-webhook", true},
		{"Bearer segredo-do-webhookX", false}, // um caractere a mais
		{"Bearer segredo-do-webhoo", false},   // um a menos
		{"Bearer outro", false},
		{"Bearer ", false},
		{"", false},
		{"Basic segredo-do-webhook", false},
	}
	for _, c := range casos {
		if got := r.autorizado(c.cab); got != c.quer {
			t.Errorf("%q: %v, quer %v", c.cab, got, c.quer)
		}
	}
	if (Rota{}).autorizado("Bearer ") {
		t.Error("segredo vazio configurado não pode aceitar «Bearer » vazio")
	}
}
