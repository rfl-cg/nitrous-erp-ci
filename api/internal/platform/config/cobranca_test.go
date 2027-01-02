package config

import "testing"

// SAAS-06: o Asaas falso nunca vale em produção nem fora do modo «sandbox»; «producao» só em produção.
func TestValidarCobrancaRecusaAsaasFalsoForaDoSandbox(t *testing.T) {
	for _, c := range []struct {
		nome string
		cfg  Config
		ok   bool
	}{
		{"desligada", Config{Env: "dev"}, true},
		{"falso no sandbox", Config{Env: "ci", CobrancaModo: "sandbox", AsaasFalso: true}, true},
		{"falso sem cobrança", Config{Env: "dev", AsaasFalso: true}, false},
		{"falso em produção", Config{Env: "prod", CobrancaModo: "sandbox", AsaasFalso: true}, false},
		{"falso no modo producao", Config{Env: "prod", CobrancaModo: "producao", AsaasFalso: true}, false},
		{"producao fora de produção", Config{Env: "dev", CobrancaModo: "producao"}, false},
	} {
		if err := c.cfg.validarCobranca(); (err == nil) != c.ok {
			t.Errorf("%s: erro = %v", c.nome, err)
		}
	}
}
