package rede

import "testing"

// Movido de seguranca/tipos_test.go no DUP-72, com os mesmos casos.
func TestMascararIP(t *testing.T) {
	for ip, want := range map[string]string{
		"203.0.113.7":             "203.0.*.*",
		"::ffff:203.0.113.7":      "203.0.*.*",
		"2001:db8:85a3::8a2e:370": "2001:db8::*",
		"":                        "",
		"nao-e-ip":                "",
	} {
		if got := MascararIP(ip); got != want {
			t.Errorf("MascararIP(%q) = %q, queria %q", ip, got, want)
		}
	}
}

func TestMascararURL(t *testing.T) {
	for bruto, want := range map[string]string{
		"https://hooks.exemplo.com/servicos/T0/B0/segredo?token=abc#x": "https://hooks.exemplo.com/…",
		"https://usuario:senha@api.exemplo.com:8443/a/b":               "https://api.exemplo.com:8443/…",
		"  http://127.0.0.1:9000/receber ":                             "http://127.0.0.1:9000/…",
		"https://exemplo.com":                                          "https://exemplo.com/…",
		"ftp://exemplo.com/x":                                          "",
		"https:x":                                                      "",
		"nao-e-url":                                                    "",
		"":                                                             "",
	} {
		if got := MascararURL(bruto); got != want {
			t.Errorf("MascararURL(%q) = %q, queria %q", bruto, got, want)
		}
	}
}
