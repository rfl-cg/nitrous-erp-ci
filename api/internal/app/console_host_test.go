package app

import (
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
)

// SEG-43: o console do dono (/v1/plataforma) só existe no host do console; a única exceção é o conjunto EXATO das rotas do WhatsApp
// da plataforma, nunca um prefixo. Estes testes não usam banco.

const hostConsoleTeste = "console.exemplo.test"

// chamaNoHost passa uma requisição GET pelo soNoHostDoConsole e devolve o status (200 = passou, 404 = barrada).
func chamaNoHost(t testing.TB, hostConfigurado, hostDaRequisicao, alvo string) int {
	t.Helper()
	h := soNoHostDoConsole(hostConfigurado)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	r := httptest.NewRequest(http.MethodGet, alvo, nil)
	r.Host = hostDaRequisicao
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func TestSoNoHostDoConsoleHostDoErp(t *testing.T) {
	const erp = "app.exemplo.test"
	for _, c := range []struct {
		alvo string
		quer int
	}{
		// as 3 rotas do WhatsApp (WA-01) seguem abertas no host do ERP
		{"/v1/plataforma/whatsapp", 200},
		{"/v1/plataforma/whatsapp/conectar", 200},
		{"/v1/plataforma/whatsapp/desconectar", 200},
		{"/v1/plataforma/whatsapp?x=1", 200},
		// o resto do console fica no host do console
		{"/v1/plataforma/auditoria", 404},
		{"/v1/plataforma/avisos", 404},
		{"/v1/plataforma/estado", 404},
		{"/v1/plataforma", 404},
		{"/v1/plataforma/", 404},
		{"/v1/plataformax", 404},
		// truques de prefixo: nada que apenas comece por «whatsapp» passa
		{"/v1/plataforma/whatsapp-x", 404},
		{"/v1/plataforma/whatsappx", 404},
		{"/v1/plataforma/whatsapp-evolution", 404},
		{"/v1/plataforma/whatsappx/conectar", 404},
		{"/v1/plataforma/whatsapp/", 404},
		{"/v1/plataforma/whatsapp/conectar/", 404},
		{"/v1/plataforma/whatsapp/conectar/extra", 404},
		{"/v1/plataforma/whatsapp/outra", 404},
		{"/v1/plataforma/whatsapp/desconectar/x", 404},
		{"/v1/plataforma/whatsapp//conectar", 404},
		{"/v1/plataforma/whatsapp/../auditoria", 404},
		{"/v1/plataforma/WhatsApp", 404},
		{"/v1/plataforma/whatsapp%20", 404},
		{"/v1/plataforma/whatsapp%2Fconectar%2Fx", 404},
		// o caminho decodificado é o que vale: letra codificada não escapa da regra
		{"/v1/%70lataforma/auditoria", 404},
		{"/v1/plataforma/%61uditoria", 404},
		{"/v1/plataforma/whatsapp%2F", 404},
		{"/v1/plataforma/whatsapp/conectar%00", 404},
		// fora do console nada muda
		{"/v1/auth/login", 200},
		{"/v1/pedidos", 200},
		{"/v1/plataforma-x/whatsapp", 404}, // também começa por /v1/plataforma: barrado
	} {
		if got := chamaNoHost(t, hostConsoleTeste, erp, c.alvo); got != c.quer {
			t.Errorf("host do ERP, %s: %d, queria %d", c.alvo, got, c.quer)
		}
	}
}

func TestSoNoHostDoConsoleHostDoConsole(t *testing.T) {
	for _, host := range []string{hostConsoleTeste, hostConsoleTeste + ":8080", "CONSOLE.Exemplo.TEST", "Console.Exemplo.Test:443"} {
		for _, alvo := range []string{
			"/v1/plataforma/auditoria", "/v1/plataforma/avisos", "/v1/plataforma", "/v1/plataformax",
			"/v1/plataforma/whatsapp", "/v1/plataforma/whatsapp/conectar", "/v1/plataforma/whatsapp-x", "/v1/auth/login",
		} {
			if got := chamaNoHost(t, hostConsoleTeste, host, alvo); got != 200 {
				t.Errorf("host %q, %s: %d, queria 200", host, alvo, got)
			}
		}
	}
	// outro host que só se parece com o do console continua barrado
	for _, host := range []string{"console.exemplo.test.evil.test", "x.console.exemplo.test", "console.exemplo.tes", ""} {
		if got := chamaNoHost(t, hostConsoleTeste, host, "/v1/plataforma/auditoria"); got != 404 {
			t.Errorf("host %q: %d, queria 404", host, got)
		}
	}
}

// Sem NITROUS_CONSOLE_HOST (dev e testes) a regra não vale: passa tudo.
func TestSoNoHostDoConsoleSemHostConfigurado(t *testing.T) {
	for _, alvo := range []string{"/v1/plataforma/auditoria", "/v1/plataforma", "/v1/plataforma/whatsapp-x", "/v1/plataforma/whatsapp"} {
		if got := chamaNoHost(t, "", "qualquer.test", alvo); got != 200 {
			t.Errorf("sem host configurado, %s: %d, queria 200", alvo, got)
		}
	}
}

// O CF Access usa o mesmo critério: no host do console, só o conjunto exato escapa do JWT; o que apenas começa por «whatsapp» o exige.
func TestRotaDoConsoleUsaConjuntoExato(t *testing.T) {
	for alvo, quer := range map[string]bool{
		"/v1/plataforma/auditoria":            true,
		"/v1/plataforma":                      true,
		"/v1/plataforma/whatsapp-x":           true,
		"/v1/plataforma/whatsappx/conectar":   true,
		"/v1/plataforma/whatsapp/":            true,
		"/v1/plataforma/whatsapp":             false,
		"/v1/plataforma/whatsapp/conectar":    false,
		"/v1/plataforma/whatsapp/desconectar": false,
		"/v1/auth/login":                      false,
		"/v1/auth/passkey/entrar":             true,
		"/v1/auth/passkey/entrar/x":           false,
		"/v1/plataformax":                     true,
		"/plataforma/auditoria":               false,
	} {
		if got := rotaDoConsole(alvo); got != quer {
			t.Errorf("rotaDoConsole(%q) = %v, queria %v", alvo, got, quer)
		}
	}
}

func TestHostSemPorta(t *testing.T) {
	for entrada, quer := range map[string]string{
		"console.exemplo.test":      "console.exemplo.test",
		"console.exemplo.test:8080": "console.exemplo.test",
		"Console.Exemplo.TEST":      "console.exemplo.test",
		"CONSOLE.Exemplo.Test:443":  "console.exemplo.test",
		"[::1]:8080":                "[::1]",
		"[::1]":                     "[::1]",
		"[2001:DB8::1]:443":         "[2001:db8::1]",
		"localhost:5173":            "localhost",
		"":                          "",
	} {
		if got := hostSemPorta(entrada); got != quer {
			t.Errorf("hostSemPorta(%q) = %q, queria %q", entrada, got, quer)
		}
	}
}

// operacoesDaPlataforma devolve os caminhos /plataforma* do OpenAPI da API montada (sem banco, sem rede), já com o prefixo /v1.
func operacoesDaPlataforma(t testing.TB) []string {
	t.Helper()
	a := New(config.Load(), &db.DB{})
	var caminhos []string
	for caminho := range a.API.OpenAPI().Paths {
		if strings.HasPrefix(caminho, "/plataforma") {
			caminhos = append(caminhos, "/v1"+caminho)
		}
	}
	sort.Strings(caminhos)
	return caminhos
}

// Contrato (SEG-43): toda rota /plataforma do OpenAPI que não está no conjunto dá 404 no host errado; as do conjunto passam; e o
// conjunto não guarda caminho que saiu do OpenAPI.
func TestPlataformaNoHostDoErpBateComOOpenAPI(t *testing.T) {
	caminhos := operacoesDaPlataforma(t)
	if len(caminhos) < 3 {
		t.Fatalf("o OpenAPI trouxe só %d caminhos /plataforma: o teste leu o documento errado", len(caminhos))
	}
	noOpenAPI := map[string]bool{}
	for _, c := range caminhos {
		noOpenAPI[c] = true
		// «{x}» do caminho vira um texto qualquer, como o chi faria com um valor de verdade.
		alvo := strings.NewReplacer("{", "x", "}", "x").Replace(c)
		quer := 404
		if plataformaNoHostDoErp[c] {
			quer = 200
		}
		if got := chamaNoHost(t, hostConsoleTeste, "app.exemplo.test", alvo); got != quer {
			t.Errorf("host do ERP, %s: %d, queria %d", alvo, got, quer)
		}
		if got := chamaNoHost(t, hostConsoleTeste, hostConsoleTeste, alvo); got != 200 {
			t.Errorf("host do console, %s: %d, queria 200", alvo, got)
		}
	}
	for c := range plataformaNoHostDoErp {
		if !noOpenAPI[c] {
			t.Errorf("%s está em plataformaNoHostDoErp, mas saiu do OpenAPI: tire da lista", c)
		}
	}
}
