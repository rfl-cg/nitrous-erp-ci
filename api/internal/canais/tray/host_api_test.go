package tray

import "testing"

// TEST-103: hostDaAPI confere o api_address que a Tray devolve no retorno da autorização. O conector só pode falar com o servidor da MESMA
// loja informada; nenhum endereço que veio do retorno e não bate com a loja pode passar como válido.
func TestHostDaAPI(t *testing.T) {
	const loja = "minhaloja.commercesuite.com.br"
	casos := []struct {
		nome, api string
		quer      bool
		host      string // conferido só quando quer = true
	}{
		// aceitos
		{"sem o campo vale a loja informada", "", true, loja},
		{"só espaços vale a loja informada", "   ", true, loja},
		{"https com /web_api", "https://minhaloja.commercesuite.com.br/web_api", true, loja},
		{"https com /web_api/", "https://minhaloja.commercesuite.com.br/web_api/", true, loja},
		{"https sem caminho", "https://minhaloja.commercesuite.com.br", true, loja},
		{"https com barra só", "https://minhaloja.commercesuite.com.br/", true, loja},
		{"espaços nas pontas", "  https://minhaloja.commercesuite.com.br/web_api  ", true, loja},
		{"maiúsculas no servidor viram o host canônico", "https://MinhaLoja.CommerceSuite.com.br/web_api", true, loja},

		// de outro servidor (ok = false: o chamador recusa a conexão)
		{"outra loja da Tray", "https://outraloja.commercesuite.com.br/web_api", false, ""},
		{"subdomínio da loja", "https://api.minhaloja.commercesuite.com.br/web_api", false, ""},
		{"domínio fora da Tray", "https://evil.com/web_api", false, ""},
		{"loja como prefixo de domínio de fora", "https://minhaloja.commercesuite.com.br.evil.com/web_api", false, ""},
		{"loja só no caminho", "https://evil.com/minhaloja.commercesuite.com.br/web_api", false, ""},
		{"loja só na consulta", "https://evil.com/web_api?h=minhaloja.commercesuite.com.br", false, ""},
		{"loja só no usuário", "https://minhaloja.commercesuite.com.br@evil.com/web_api", false, ""},
		{"usuário antes da loja certa", "https://evil@minhaloja.commercesuite.com.br/web_api", false, ""},
		{"endereço IP", "https://127.0.0.1/web_api", false, ""},
		{"localhost", "https://localhost/web_api", false, ""},
		{"nome interno", "https://minhaloja.commercesuite.com.br.internal/web_api", false, ""},

		// formato recusado mesmo no servidor certo
		{"http sem TLS", "http://minhaloja.commercesuite.com.br/web_api", false, ""},
		{"sem esquema", "minhaloja.commercesuite.com.br/web_api", false, ""},
		{"esquema relativo", "//minhaloja.commercesuite.com.br/web_api", false, ""},
		{"outro esquema", "ftp://minhaloja.commercesuite.com.br/web_api", false, ""},
		{"com porta", "https://minhaloja.commercesuite.com.br:8443/web_api", false, ""},
		{"com porta 443", "https://minhaloja.commercesuite.com.br:443/web_api", false, ""},
		{"com consulta", "https://minhaloja.commercesuite.com.br/web_api?x=1", false, ""},
		{"com fragmento", "https://minhaloja.commercesuite.com.br/web_api#x", false, ""},
		{"com usuário e senha", "https://u:p@minhaloja.commercesuite.com.br/web_api", false, ""},
		{"caminho além de /web_api", "https://minhaloja.commercesuite.com.br/web_api/extra", false, ""},
		{"outro caminho", "https://minhaloja.commercesuite.com.br/admin", false, ""},
		{"/web_api em maiúsculas", "https://minhaloja.commercesuite.com.br/WEB_API", false, ""},
		{"ponto final no host", "https://minhaloja.commercesuite.com.br./web_api", false, ""},
		{"barra invertida", `https://evil.com\@minhaloja.commercesuite.com.br/web_api`, false, ""},
		{"quebra de linha na ponta sai no TrimSpace", "https://minhaloja.commercesuite.com.br/web_api\n", true, loja},
		{"controle no meio", "https://minha\nloja.commercesuite.com.br/web_api", false, ""},
		{"só o esquema", "https://", false, ""},
		{"lixo", "não é um endereço", false, ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			host, ok := hostDaAPI(c.api, loja)
			if ok != c.quer {
				t.Fatalf("hostDaAPI(%q, %q) ok = %v, quero %v (host %q)", c.api, loja, ok, c.quer, host)
			}
			if c.quer && host != c.host {
				t.Fatalf("hostDaAPI(%q) host = %q, quero %q", c.api, host, c.host)
			}
		})
	}
}

// Nenhum retorno aceito pode apontar para fora da loja informada, qualquer que seja a loja.
func TestHostDaAPIAceitoEhSempreAMesmaLoja(t *testing.T) {
	for _, loja := range []string{"a.commercesuite.com.br", "loja-1.commercesuite.com.br", "x.y.commercesuite.com.br"} {
		for _, api := range []string{"", "https://" + loja + "/web_api", "https://" + loja, "https://a.commercesuite.com.br/web_api"} {
			if host, ok := hostDaAPI(api, loja); ok && host != loja {
				t.Fatalf("hostDaAPI(%q, %q) aceitou o host %q, que não é a loja", api, loja, host)
			}
		}
	}
}
