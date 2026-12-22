package iam

import "testing"

func TestIPPermitido(t *testing.T) {
	for _, c := range []struct {
		regra, ip string
		quer      bool
	}{
		{"192.0.2.0/24", "192.0.2.19:8888", true}, {"192.0.2.0/24", "192.0.3.19", false},
		{"2001:db8::/32", "[2001:db8::1]:80", true}, {"2001:db8::/32", "2001:db9::1", false},
		{"192.0.2.1", "::ffff:192.0.2.1", true}, {"192.0.2.1", "", false},
	} {
		if got := IPPermitido([]string{c.regra}, c.ip); got != c.quer {
			t.Errorf("%+v: %v", c, got)
		}
	}
	if !IPPermitido(nil, "") {
		t.Fatal("sem regras deve preservar acesso")
	}
}
