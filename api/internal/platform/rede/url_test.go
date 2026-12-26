package rede

import (
	"strings"
	"testing"
)

func TestValidarURL(t *testing.T) {
	longa := "https://a.com/" + strings.Repeat("x", 2100)
	casos := []struct {
		nome, bruto string
		r           Regras
		quer        MotivoURL
	}{
		{"https sem regras", "https://a.com", Regras{}, URLOk},
		{"http sem regras", "http://a.com", Regras{}, URLOk},
		{"http com SoHTTPS", "http://a.com", Regras{SoHTTPS: true}, URLEsquema},
		{"https com SoHTTPS", "https://a.com", Regras{SoHTTPS: true}, URLOk},
		{"localhost com porta, HTTPLocal", "http://localhost:8080", Regras{SoHTTPS: true, HTTPLocal: true}, URLOk},
		{"127.0.0.1, HTTPLocal", "http://127.0.0.1:3000/cb", Regras{SoHTTPS: true, HTTPLocal: true}, URLOk},
		{"::1, HTTPLocal", "http://[::1]:3000/cb", Regras{SoHTTPS: true, HTTPLocal: true}, URLOk},
		{"localhost sem HTTPLocal", "http://localhost:8080", Regras{SoHTTPS: true}, URLEsquema},
		{"host público com http e HTTPLocal", "http://a.com", Regras{SoHTTPS: true, HTTPLocal: true}, URLEsquema},
		{"localhost.a.com não é local", "http://localhost.a.com", Regras{SoHTTPS: true, HTTPLocal: true}, URLEsquema},
		{"LOCALHOST maiúsculo não é local (como sempre)", "http://LOCALHOST", Regras{SoHTTPS: true, HTTPLocal: true}, URLEsquema},
		{"usuário e senha, sem regra", "https://u:p@a.com", Regras{}, URLOk},
		{"usuário e senha, SemUsuario", "https://u:p@a.com", Regras{SemUsuario: true}, URLUsuario},
		{"só usuário, SemUsuario", "https://u@a.com", Regras{SemUsuario: true}, URLUsuario},
		{"fragmento, sem regra", "https://a.com/#x", Regras{}, URLOk},
		{"fragmento, SemFragmento", "https://a.com/#x", Regras{SemFragmento: true}, URLFragmento},
		{"query, sem regra", "https://a.com?x=1", Regras{}, URLOk},
		{"query, SemQuery", "https://a.com?x=1", Regras{SemQuery: true}, URLQuery},
		{"? solto no fim passa (como sempre)", "https://a.com/?", Regras{SemQuery: true}, URLOk},
		{"porta, sem regra", "https://a.com:8443", Regras{}, URLOk},
		{"porta, SemPorta", "https://a.com:8443", Regras{SemPorta: true}, URLPorta},
		{"IPv4, sem regra", "https://10.0.0.1", Regras{}, URLOk},
		{"IPv4, SemIP", "https://10.0.0.1", Regras{SemIP: true}, URLIP},
		{"IPv6, SemIP", "https://[2001:db8::1]/x", Regras{SemIP: true}, URLIP},
		{"nome, SemIP", "https://a.com", Regras{SemIP: true}, URLOk},
		{"localhost não é IP", "https://localhost", Regras{SemIP: true}, URLOk},
		{"sem esquema (//a.com)", "//a.com", Regras{}, URLEsquema},
		{"sem esquema (a.com)", "a.com", Regras{}, URLEsquema},
		{"esquema perigoso", "javascript:alert(1)", Regras{}, URLEsquema},
		{"ftp", "ftp://a.com", Regras{}, URLEsquema},
		{"vazio", "", Regras{}, URLEsquema},
		{"https sem host, sem regra", "https://", Regras{}, URLOk},
		{"https sem host, ExigeHost", "https://", Regras{ExigeHost: true}, URLSemHost},
		{"só a porta, ExigeHost", "https://:8443", Regras{ExigeHost: true}, URLSemHost},
		{"opaco, ExigeHost", "https:a.com", Regras{ExigeHost: true}, URLSemHost},
		{"sem host vem antes do esquema (javascript:)", "javascript:alert(1)", Regras{ExigeHost: true}, URLSemHost},
		{"sem host vem antes do esquema (a.com)", "a.com", Regras{ExigeHost: true}, URLSemHost},
		{"esquema errado com host", "ftp://a.com", Regras{ExigeHost: true}, URLEsquema},
		{"não lê (porta inválida)", "https://a.com:xx", Regras{}, URLInvalida},
		{"não lê (caractere de controle)", "https://a.com/\x7f", Regras{}, URLInvalida},
		{"2 100 bytes, MaxBytes 2 000", longa, Regras{MaxBytes: 2000}, URLLonga},
		{"2 100 bytes, sem MaxBytes", longa, Regras{}, URLOk},
		{"2 000 bytes exatos, MaxBytes 2 000", "https://a.com/" + strings.Repeat("x", 2000-len("https://a.com/")), Regras{MaxBytes: 2000}, URLOk},
		{"esquema vem antes do tamanho", "ftp://a.com/" + strings.Repeat("x", 2100), Regras{MaxBytes: 2000}, URLEsquema},
	}
	for _, c := range casos {
		u, got := ValidarURL(c.bruto, c.r)
		if got != c.quer {
			t.Errorf("%s: %q deu motivo %d, queria %d", c.nome, c.bruto, got, c.quer)
		}
		if (got == URLOk) != (u != nil) {
			t.Errorf("%s: o endereço lido (%v) tem de vir só quando o motivo é URLOk", c.nome, u)
		}
	}
}

func TestEhHTTPSeEhHTTP(t *testing.T) {
	for s, quer := range map[string]bool{"https://a.com": true, "http://a.com": false, "HTTPS://a.com": false, "": false, "a.com": false} {
		if EhHTTPS(s) != quer {
			t.Errorf("EhHTTPS(%q) != %v", s, quer)
		}
	}
	u, _ := ValidarURL("http://a.com", Regras{})
	if !EhHTTP(u) {
		t.Error("EhHTTP(http) deveria ser verdadeiro")
	}
	u, _ = ValidarURL("https://a.com", Regras{})
	if EhHTTP(u) {
		t.Error("EhHTTP(https) deveria ser falso")
	}
}

// DUP-253: URLDeAPI (antes api() da Stone e do Mercado Pago, idênticas).
func TestURLDeAPI(t *testing.T) {
	casos := []struct {
		nome       string
		producao   bool
		teste, pad string
		want       string
	}{
		{"produção ignora a de teste", true, "http://127.0.0.1:9", "https://api.x.com", "https://api.x.com"},
		{"fora de produção usa a de teste sem a barra final", false, "http://127.0.0.1:9//", "https://api.x.com", "http://127.0.0.1:9"},
		{"teste vazio cai no padrão", false, "", "https://api.x.com", "https://api.x.com"},
		{"produção sem teste", true, "", "https://api.x.com", "https://api.x.com"},
	}
	for _, c := range casos {
		if got := URLDeAPI(c.producao, c.teste, c.pad); got != c.want {
			t.Errorf("%s: %q, quer %q", c.nome, got, c.want)
		}
	}
}
